package lenovo

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/premday/firmirror/pkg/lvfs"
)

// installInfo is what an InstallXML says about its package.
type installInfo struct {
	Name              string
	Description       string
	Version           string
	Category          string
	SoftwareElementID string
	BuildNumber       string
	MachineTypes      []string
	ReleaseDate       time.Time
	RebootRequired    bool
}

var (
	// versionPattern takes the version out of "Version 3.70 -[d8e144c-3.70]-".
	versionPattern = regexp.MustCompile(`^Version\s+(\S+)`)
	// machineTypePattern takes the machine type out of
	// "Lenovo ThinkSystem SR645 Server-[7D2X]-".
	machineTypePattern = regexp.MustCompile(`\[([0-9A-Za-z]{4})\]`)
	// plainMachineTypePattern is a machine type given as it is.
	plainMachineTypePattern = regexp.MustCompile(`^[0-9A-Za-z]{4}$`)
)

func parseInstallXML(data []byte) (*installInfo, error) {
	var document cimDocument
	if err := xml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parsing the InstallXML: %w", err)
	}

	properties := map[string]string{}
	for _, property := range document.Instance.Properties {
		properties[property.Name] = strings.TrimSpace(property.Value)
	}
	arrays := map[string][]string{}
	for _, array := range document.Instance.Arrays {
		arrays[array.Name] = array.Values
	}

	info := &installInfo{
		Name:              properties["Name"],
		Description:       properties["description"],
		Category:          properties["category"],
		SoftwareElementID: properties["SoftwareElementID"],
		BuildNumber:       properties["buildNumber"],
		MachineTypes:      machineTypes(arrays["applicableMachineTypes"]),
	}
	if match := versionPattern.FindStringSubmatch(properties["Version"]); match != nil {
		info.Version = match[1]
	}
	if info.Name == "" || info.Version == "" || info.Category == "" || info.SoftwareElementID == "" {
		return nil, fmt.Errorf("the InstallXML has no name, version, category or software element ID")
	}
	if len(info.MachineTypes) == 0 {
		return nil, fmt.Errorf("the InstallXML applies to no machine type")
	}

	releaseDate, err := parseCIMDate(properties["releaseDate"])
	if err != nil {
		return nil, err
	}
	info.ReleaseDate = releaseDate

	// The codes are IBM's rebootRequired, of which only zero is known to mean
	// nothing has to restart.
	reboot, err := strconv.Atoi(properties["rebootRequired"])
	if err != nil {
		return nil, fmt.Errorf("invalid rebootRequired %q: %w", properties["rebootRequired"], err)
	}
	info.RebootRequired = reboot != 0
	return info, nil
}

// machineTypes returns the sorted, distinct machine types of the values of
// applicableMachineTypes.
func machineTypes(values []string) []string {
	var types []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if match := machineTypePattern.FindStringSubmatch(value); match != nil {
			types = append(types, strings.ToUpper(match[1]))
		} else if plainMachineTypePattern.MatchString(value) {
			types = append(types, strings.ToUpper(value))
		}
	}
	slices.Sort(types)
	return slices.Compact(types)
}

// parseCIMDate reads a CIM datetime such as "20250808000000.000000-300": the
// date and time, then the offset to UTC in minutes.
func parseCIMDate(value string) (time.Time, error) {
	if len(value) < 14 {
		return time.Time{}, fmt.Errorf("invalid releaseDate %q", value)
	}
	local, err := time.Parse("20060102150405", value[:14])
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid releaseDate %q: %w", value, err)
	}
	offset := 0
	if rest := value[14:]; len(rest) > 7 && (rest[7] == '+' || rest[7] == '-') {
		offset, err = strconv.Atoi(rest[7:])
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid offset in releaseDate %q: %w", value, err)
		}
	}
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.FixedZone("", offset*60)), nil
}

// buildAppStream converts an InstallXML to an AppStream component.
func buildAppStream(info *installInfo) (*lvfs.Component, error) {
	out := lvfs.Component{
		Type:            "firmware",
		MetadataLicense: "proprietary",
		ProjectLicense:  "proprietary",
		DeveloperName:   "Lenovo",
		Name:            info.Name,
		Summary:         info.Name,
	}

	// The package ID is keyed on the kind of firmware and the machines it is for:
	// Lenovo ships one package per platform family for the same device, and a
	// shared ID would merge their releases and offer a machine a payload it cannot
	// flash.
	out.ID = fmt.Sprintf("com.lenovo.%s", componentUUID(info.Category, info.MachineTypes))

	guid, err := deviceGUID(info.Category, info.SoftwareElementID)
	if err != nil {
		return nil, err
	}
	out.Provides = append(out.Provides, lvfs.Firmware{Type: "flashed", Text: guid})

	if info.Description != "" && info.Description != info.Name {
		out.Description = lvfs.Description{
			Value: "<p>" + html.EscapeString(info.Description) + "</p>",
		}
	}

	if info.RebootRequired {
		out.Custom = append(out.Custom,
			lvfs.Custom{Key: "LVFS::DeviceFlags", Value: "skips-restart"},
			lvfs.Custom{Key: "LVFS::UpdateMessage", Value: "Reboot is required for the update to take effect."},
		)
	}

	switch info.Category {
	case "UEFI":
		out.Categories = append(out.Categories, "X-System")
	case "XCC":
		out.Categories = append(out.Categories, "X-BaseboardManagementController")
	}

	// The severity is left out: its codes are not published.
	out.Releases = append(out.Releases, lvfs.Release{
		Version:     info.Version,
		Date:        info.ReleaseDate.Format(time.DateOnly),
		Timestamp:   info.ReleaseDate.Unix(),
		Description: out.Description,
	})

	out.Custom = append(out.Custom, lvfs.Custom{
		Key:   "LVFS::UpdateProtocol",
		Value: "org.dmtf.redfish",
	}, lvfs.Custom{
		Key: "LVFS::DeviceIntegrity",
		// The image the BMC takes carries a Lenovo signature it checks itself
		Value: "signed",
	})

	return &out, nil
}

// componentUUID keys a component on its kind of firmware and the machine types it
// applies to.
func componentUUID(category string, machineTypes []string) string {
	seed := fmt.Sprintf("%s&MACHINETYPES_%s", category, strings.Join(machineTypes, ","))
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(seed)).String()
}

// checkSHA1 compares data to the SHA1 the catalog gives. A catalog that gives
// none cannot be checked against.
func checkSHA1(data []byte, want string) error {
	if want == "" {
		return nil
	}
	sum := sha1.Sum(data)
	return compareSHA1(hex.EncodeToString(sum[:]), want)
}

func checkFileSHA1(file, want string) error {
	if want == "" {
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha1.New()
	if _, err := io.Copy(hash, f); err != nil {
		return fmt.Errorf("hashing %s: %w", file, err)
	}
	return compareSHA1(hex.EncodeToString(hash.Sum(nil)), want)
}

func compareSHA1(got, want string) error {
	if !strings.EqualFold(got, strings.TrimSpace(want)) {
		return fmt.Errorf("SHA1 is %s, the catalog says %s", got, want)
	}
	return nil
}
