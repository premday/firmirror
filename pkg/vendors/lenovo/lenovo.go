package lenovo

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/premday/firmirror/pkg/firmirror"
	"github.com/premday/firmirror/pkg/lvfs"
	"github.com/premday/firmirror/pkg/utils"
)

// DefaultCatalogURL is the service Lenovo's own tools ask for the packages of a
// machine type.
const DefaultCatalogURL = "https://support.lenovo.com/services/ContentService/SearchDrivers"

// requestInterval is the pause between two queries of the catalog. Lenovo's site
// filters the clients that hammer it, and a mirror has no reason to hurry.
var requestInterval = 5 * time.Second

// maxResponseBytes caps what the catalog may answer for one machine type; the
// largest seen is a few hundred kilobytes.
const maxResponseBytes = 64 << 20

// maxMetadataBytes caps an InstallXML, which is about ten kilobytes.
const maxMetadataBytes = 4 << 20

// updatableComponents are the catalog components a BMC flashes over Redfish and
// fwupd then offers. The others are tools, drivers and images, and LXPM, which
// fwupd does not update.
var updatableComponents = []string{"XCC", "UEFI"}

// osIndependent is part of the FixID of a package that is not tied to an
// operating system, which is what a BMC needs: it runs none of ours.
const osIndependent = "_anyos_"

var machineTypeFormat = regexp.MustCompile(`^[0-9A-Za-z]{4}$`)

// NormalizeMachineTypes checks the machine types asked for, which must be there
// and four letters or digits each, and returns them in upper case without
// repeats. Lenovo has no list of all of them to default to.
func NormalizeMachineTypes(machineTypes []string) ([]string, error) {
	if len(machineTypes) == 0 {
		return nil, fmt.Errorf("at least one machine type is required, such as 7D2X: Lenovo lists its firmware per machine type")
	}
	normalized := make([]string, 0, len(machineTypes))
	for _, machineType := range machineTypes {
		machineType = strings.TrimSpace(machineType)
		if !machineTypeFormat.MatchString(machineType) {
			return nil, fmt.Errorf("invalid machine type %q: it is four letters or digits, such as 7D2X", machineType)
		}
		normalized = append(normalized, strings.ToUpper(machineType))
	}
	slices.Sort(normalized)
	return slices.Compact(normalized), nil
}

// NewLenovoVendor creates a new Lenovo vendor instance for the machine types.
func NewLenovoVendor(machineTypes []string, catalogURL string) *LenovoVendor {
	if catalogURL == "" {
		catalogURL = DefaultCatalogURL
	}
	return &LenovoVendor{CatalogURL: catalogURL, MachineTypes: machineTypes}
}

// FetchCatalog implements the Vendor interface
func (lv *LenovoVendor) FetchCatalog(ctx context.Context) (firmirror.Catalog, error) {
	ctx = utils.WithUserAgent(ctx, UserAgent)
	slog.Warn("Lenovo support is beta: it has not been formally tested, on a device or otherwise")
	slog.Warn("Lenovo device GUIDs follow a layout of the SoftwareId a BMC reports that is read from examples, not confirmed: check them against the FirmwareInventory of a real XCC before relying on this mirror")

	entries := map[string]*LenovoFirmwareEntry{}
	for i, machineType := range lv.MachineTypes {
		if i > 0 {
			if err := utils.Sleep(ctx, requestInterval); err != nil {
				return nil, err
			}
		}
		packages, err := lv.search(ctx, machineType)
		if err != nil {
			return nil, err
		}
		found := 0
		for _, pkg := range packages {
			entry, ok := newEntry(pkg)
			if !ok {
				continue
			}
			found++
			if _, known := entries[pkg.FixID]; !known {
				entries[pkg.FixID] = entry
			}
		}
		if found == 0 {
			slog.Warn("No Lenovo firmware to mirror for this machine type", "machine_type", machineType)
		}
	}

	catalog := &LenovoCatalog{}
	for _, fixID := range sortedKeys(entries) {
		catalog.Entries = append(catalog.Entries, entries[fixID])
	}
	return catalog, nil
}

// search asks the catalog for the packages that apply to a machine type whatever
// the operating system: an operating system it does not know gets those that
// name none.
func (lv *LenovoVendor) search(ctx context.Context, machineType string) ([]Package, error) {
	body, err := json.Marshal(searchRequest{
		IsLatest:            "true",
		QueryType:           "SUP",
		IsIncludeData:       "true",
		IsIncludeMetaData:   "true",
		IsIncludeRequisites: "true",
		SelectSupersedes:    "3",
		ComponentID:         "NoBundle",
		TargetInfos:         []targetInfo{{MachineType: machineType, OperatingSystem: "None"}},
	})
	if err != nil {
		return nil, fmt.Errorf("encoding the Lenovo query: %w", err)
	}

	answer, err := utils.PostJSON(ctx, lv.CatalogURL, body, maxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("querying the Lenovo catalog for machine type %s: %w", machineType, err)
	}
	return parseSearchResponse(answer, machineType)
}

func parseSearchResponse(answer []byte, machineType string) ([]Package, error) {
	var response searchResponse
	if err := json.Unmarshal(answer, &response); err != nil {
		return nil, fmt.Errorf("decoding the Lenovo catalog for machine type %s: %w", machineType, err)
	}
	if response.ResultCode != 0 {
		message := ""
		if response.Message != nil {
			message = *response.Message
		}
		return nil, fmt.Errorf("the Lenovo catalog refused the query for machine type %s: code %d %s", machineType, response.ResultCode, message)
	}
	return response.Data, nil
}

// newEntry makes an entry of a package a BMC can flash: an XCC or UEFI package
// that names no operating system, with its payload and its InstallXML.
func newEntry(pkg Package) (*LenovoFirmwareEntry, bool) {
	if !strings.Contains(pkg.FixID, osIndependent) || !slices.Contains(updatableComponents, pkg.ComponentID) {
		return nil, false
	}

	entry := &LenovoFirmwareEntry{Package: pkg}
	for _, file := range pkg.Files {
		switch {
		case file.Type == "Fix" && strings.HasSuffix(file.URL, ".uxz"):
			entry.PayloadURL, entry.PayloadSHA1 = file.URL, file.FileHash
			entry.Filename = path.Base(file.URL)
		case file.Type == "InstallXML":
			entry.MetadataURL, entry.MetadataSHA1 = file.URL, file.FileHash
		}
	}
	if entry.PayloadURL == "" || entry.MetadataURL == "" {
		return nil, false
	}
	return entry, true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// RetrieveFirmware implements the Vendor interface
func (lv *LenovoVendor) RetrieveFirmware(ctx context.Context, entry firmirror.FirmwareEntry, tmpDir string) error {
	lenovoEntry, ok := entry.(*LenovoFirmwareEntry)
	if !ok {
		return fmt.Errorf("invalid entry type for Lenovo vendor")
	}
	ctx = utils.WithUserAgent(ctx, UserAgent)

	metadata, err := readMetadata(ctx, lenovoEntry.MetadataURL)
	if err != nil {
		return fmt.Errorf("downloading Lenovo metadata %s: %w", lenovoEntry.MetadataURL, err)
	}
	if err := checkSHA1(metadata, lenovoEntry.MetadataSHA1); err != nil {
		return fmt.Errorf("Lenovo metadata %s: %w", lenovoEntry.MetadataURL, err)
	}
	lenovoEntry.InstallXML = metadata

	payload := filepath.Join(tmpDir, filepath.Base(lenovoEntry.Filename))
	if _, err := os.Stat(payload); os.IsNotExist(err) {
		if err := utils.DownloadFileToDest(ctx, lenovoEntry.PayloadURL, payload); err != nil {
			return fmt.Errorf("downloading Lenovo firmware %s: %w", lenovoEntry.Filename, err)
		}
	}
	if err := checkFileSHA1(payload, lenovoEntry.PayloadSHA1); err != nil {
		os.Remove(payload)
		return fmt.Errorf("Lenovo firmware %s: %w", lenovoEntry.Filename, err)
	}
	return nil
}

// readMetadata downloads an InstallXML, which the catalog hashed.
func readMetadata(ctx context.Context, source string) ([]byte, error) {
	reader, err := utils.DownloadFile(ctx, source)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return utils.ReadAllLimited(reader, maxMetadataBytes, utils.Redacted(source))
}

// ListEntries implements the Catalog interface for LenovoCatalog
func (lc *LenovoCatalog) ListEntries() []firmirror.FirmwareEntry {
	entries := make([]firmirror.FirmwareEntry, 0, len(lc.Entries))
	for _, entry := range lc.Entries {
		entries = append(entries, entry)
	}
	return entries
}

// GetFilename implements the FirmwareEntry interface
func (lfe *LenovoFirmwareEntry) GetFilename() string {
	return lfe.Filename
}

// GetSourceURL implements the FirmwareEntry interface. It is the package on
// Lenovo's own servers, where the readme and the change history sit next to it.
func (lfe *LenovoFirmwareEntry) GetSourceURL() string {
	return lfe.PayloadURL
}

// ToAppstream implements the FirmwareEntry interface. The InstallXML must have
// been retrieved first.
func (lfe *LenovoFirmwareEntry) ToAppstream() ([]lvfs.Component, error) {
	if lfe.InstallXML == nil {
		return nil, fmt.Errorf("firmware must be retrieved first using RetrieveFirmware")
	}
	info, err := parseInstallXML(lfe.InstallXML)
	if err != nil {
		return nil, fmt.Errorf("reading the metadata of %s: %w", lfe.Package.FixID, err)
	}
	// An unsigned build is one a BMC refuses to flash, and fwupd gives it another
	// identity: it is not published.
	if unsignedBuild(info.BuildNumber) {
		slog.Warn("Skipping an unsigned Lenovo build", "firmware", lfe.Package.FixID, "build", info.BuildNumber)
		return nil, nil
	}
	component, err := buildAppStream(info)
	if err != nil {
		return nil, fmt.Errorf("converting %s: %w", lfe.Package.FixID, err)
	}
	return []lvfs.Component{*component}, nil
}
