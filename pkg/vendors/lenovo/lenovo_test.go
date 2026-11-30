package lenovo

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	uefiFixID = "lnvgy_fw_uefi_d8e144c-3.70_anyos_32-64"
	xccFixID  = "lnvgy_fw_xcc_d8bt68j-6.12_anyos_noarch"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

// fastInterval removes the pause between two queries for the length of a test.
func fastInterval(t *testing.T) {
	t.Helper()
	saved := requestInterval
	requestInterval = time.Millisecond
	t.Cleanup(func() { requestInterval = saved })
}

// lenovoSite serves the catalog fixture and the files it names, the way the real
// one does, with the URLs of the fixture pointing at itself. The payloads are
// made up, and the catalog says their SHA1.
type lenovoSite struct {
	*httptest.Server
	mu       sync.Mutex
	queries  []searchRequest
	agents   []string
	payloads map[string][]byte
}

func newLenovoSite(t *testing.T) *lenovoSite {
	t.Helper()
	site := &lenovoSite{payloads: map[string][]byte{}}
	site.Server = httptest.NewServer(http.HandlerFunc(site.serve))
	t.Cleanup(site.Close)
	return site
}

func (s *lenovoSite) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.agents = append(s.agents, r.UserAgent())
	s.mu.Unlock()

	if r.Method == http.MethodPost {
		var query searchRequest
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &query); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.queries = append(s.queries, query)
		s.mu.Unlock()
		_, _ = w.Write(s.catalog())
		return
	}

	name := filepath.Base(r.URL.Path)
	if data, ok := s.payloads[name]; ok {
		_, _ = w.Write(data)
		return
	}
	if data, err := os.ReadFile(filepath.Join("testdata", name)); err == nil {
		_, _ = w.Write(data)
		return
	}
	http.NotFound(w, r)
}

// catalog is the fixture with its files moved to the site and its hashes made to
// match what the site serves.
func (s *lenovoSite) catalog() []byte {
	var response searchResponse
	data, err := os.ReadFile(filepath.Join("testdata", "searchdrivers.json"))
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, &response); err != nil {
		panic(err)
	}
	for i := range response.Data {
		for j, file := range response.Data[i].Files {
			name := filepath.Base(file.URL)
			response.Data[i].Files[j].URL = s.URL + "/mig/" + name
			switch {
			case file.Type == "Fix":
				payload := []byte("payload of " + name)
				s.payloads[name] = payload
				response.Data[i].Files[j].FileHash = sha1Hex(payload)
			case file.Type == "InstallXML":
				if xml, err := os.ReadFile(filepath.Join("testdata", name)); err == nil {
					response.Data[i].Files[j].FileHash = sha1Hex(xml)
				}
			}
		}
	}
	out, err := json.Marshal(response)
	if err != nil {
		panic(err)
	}
	return out
}

func catalogEntries(t *testing.T, vendor *LenovoVendor) map[string]*LenovoFirmwareEntry {
	t.Helper()
	catalog, err := vendor.FetchCatalog(context.Background())
	require.NoError(t, err)
	entries := map[string]*LenovoFirmwareEntry{}
	for _, entry := range catalog.ListEntries() {
		lenovoEntry := entry.(*LenovoFirmwareEntry)
		entries[lenovoEntry.Package.FixID] = lenovoEntry
	}
	return entries
}

func TestFetchCatalogAsksOncePerMachineTypeWithTheLenovoUserAgent(t *testing.T) {
	fastInterval(t)
	site := newLenovoSite(t)

	entries := catalogEntries(t, NewLenovoVendor([]string{"7D2X", "7D2Y"}, site.URL))

	require.Len(t, site.queries, 2)
	for i, machineType := range []string{"7D2X", "7D2Y"} {
		query := site.queries[i]
		require.Len(t, query.TargetInfos, 1)
		assert.Equal(t, machineType, query.TargetInfos[0].MachineType)
		assert.Equal(t, "None", query.TargetInfos[0].OperatingSystem, "an operating system the catalog does not know gets the OS independent packages")
		assert.Equal(t, "SUP", query.QueryType)
		assert.Equal(t, "NoBundle", query.ComponentID)
	}
	for _, agent := range site.agents {
		assert.Equal(t, UserAgent, agent)
	}
	assert.Len(t, entries, 2, "a package both machine types get is listed once")
}

func TestFetchCatalogKeepsOnlyWhatARedfishUpdateCanFlash(t *testing.T) {
	fastInterval(t)
	site := newLenovoSite(t)

	entries := catalogEntries(t, NewLenovoVendor([]string{"7D2X"}, site.URL))

	assert.Contains(t, entries, uefiFixID)
	assert.Contains(t, entries, xccFixID)
	assert.NotContains(t, entries, "lnvgy_fw_lxpm_all136g-3.28.03_anyos_noarch", "fwupd does not update LXPM")
	assert.NotContains(t, entries, "lnvgy_fw_retimer_1.15.1-0_platform_x86-64", "a package for a platform is not OS independent")
	assert.NotContains(t, entries, "lnvgy_utl_lxce_bmu-1.0.1-3.1.27_anyos_32-64", "a tool is not firmware")
	assert.Len(t, entries, 2)

	uefi := entries[uefiFixID]
	assert.Equal(t, uefiFixID+".uxz", uefi.GetFilename())
	assert.True(t, strings.HasSuffix(uefi.GetSourceURL(), uefiFixID+".uxz"))
}

func TestFetchCatalogPausesBetweenQueries(t *testing.T) {
	saved := requestInterval
	requestInterval = 150 * time.Millisecond
	t.Cleanup(func() { requestInterval = saved })
	site := newLenovoSite(t)

	start := time.Now()
	catalogEntries(t, NewLenovoVendor([]string{"7D2X", "7D2Y", "7D2V"}, site.URL))

	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond)
}

func TestFetchCatalogSaysWhatTheCatalogRefused(t *testing.T) {
	fastInterval(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ResultCode":3,"Message":"bad query","Data":[]}`))
	}))
	defer server.Close()

	_, err := NewLenovoVendor([]string{"7D2X"}, server.URL).FetchCatalog(context.Background())

	assert.ErrorContains(t, err, "machine type 7D2X")
	assert.ErrorContains(t, err, "bad query")
}

func TestFetchCatalogIsEmptyForAMachineTypeWithNoFirmware(t *testing.T) {
	fastInterval(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ResultCode":0,"Message":"No result!","Data":[],"FixIdsNotFound":[]}`))
	}))
	defer server.Close()

	catalog, err := NewLenovoVendor([]string{"ZZZZ"}, server.URL).FetchCatalog(context.Background())

	require.NoError(t, err)
	assert.Empty(t, catalog.ListEntries())
}

func TestRetrieveFirmwareDownloadsAndChecksThePayloadAndTheMetadata(t *testing.T) {
	fastInterval(t)
	site := newLenovoSite(t)
	vendor := NewLenovoVendor([]string{"7D2X"}, site.URL)
	entry := catalogEntries(t, vendor)[uefiFixID]
	tmpDir := t.TempDir()

	require.NoError(t, vendor.RetrieveFirmware(context.Background(), entry, tmpDir))

	payload, err := os.ReadFile(filepath.Join(tmpDir, entry.GetFilename()))
	require.NoError(t, err)
	assert.Equal(t, "payload of "+uefiFixID+".uxz", string(payload))
	assert.Equal(t, readTestdata(t, uefiFixID+".xml"), entry.InstallXML)
	for _, agent := range site.agents {
		assert.Equal(t, UserAgent, agent)
	}
}

func TestRetrieveFirmwareRefusesAPayloadThatIsNotTheOneTheCatalogHashed(t *testing.T) {
	fastInterval(t)
	site := newLenovoSite(t)
	vendor := NewLenovoVendor([]string{"7D2X"}, site.URL)
	entry := catalogEntries(t, vendor)[uefiFixID]
	entry.PayloadSHA1 = sha1Hex([]byte("something else"))
	tmpDir := t.TempDir()

	err := vendor.RetrieveFirmware(context.Background(), entry, tmpDir)

	assert.ErrorContains(t, err, "SHA1")
	assert.NoFileExists(t, filepath.Join(tmpDir, entry.GetFilename()), "a payload that failed its check is not kept")
}

func TestRetrieveFirmwareRefusesMetadataThatIsNotTheOneTheCatalogHashed(t *testing.T) {
	fastInterval(t)
	site := newLenovoSite(t)
	vendor := NewLenovoVendor([]string{"7D2X"}, site.URL)
	entry := catalogEntries(t, vendor)[xccFixID]
	entry.MetadataSHA1 = sha1Hex([]byte("something else"))

	err := vendor.RetrieveFirmware(context.Background(), entry, t.TempDir())

	assert.ErrorContains(t, err, "SHA1")
}

func TestToAppstreamNeedsTheFirmwareToBeRetrievedFirst(t *testing.T) {
	_, err := (&LenovoFirmwareEntry{}).ToAppstream()

	assert.ErrorContains(t, err, "RetrieveFirmware")
}

func TestParseInstallXMLReadsWhatThePackageSaysAboutItself(t *testing.T) {
	for _, tc := range []struct {
		file         string
		name         string
		version      string
		category     string
		element      string
		machineTypes []string
		date         string
		reboot       bool
	}{
		{
			file:         uefiFixID + ".xml",
			name:         "Lenovo System UEFI/BIOS Firmware",
			version:      "3.70",
			category:     "UEFI",
			element:      "D8E1",
			machineTypes: []string{"7D2V", "7D2W", "7D2X", "7D2Y", "7D43", "7D82"},
			date:         "2025-10-30",
			reboot:       true,
		},
		{
			file:         xccFixID + ".xml",
			name:         "Lenovo XClarity Controller (XCC/BMC) Firmware",
			version:      "6.12",
			category:     "XCC",
			element:      "D8BT",
			machineTypes: []string{"7D2V", "7D2W", "7D2X", "7D2Y", "7D5U"},
			date:         "2025-08-08",
			reboot:       false,
		},
	} {
		t.Run(tc.category, func(t *testing.T) {
			info, err := parseInstallXML(readTestdata(t, tc.file))

			require.NoError(t, err)
			assert.Equal(t, tc.name, info.Name)
			assert.Equal(t, tc.version, info.Version)
			assert.Equal(t, tc.category, info.Category)
			assert.Equal(t, tc.element, info.SoftwareElementID)
			assert.Equal(t, tc.machineTypes, info.MachineTypes, "a machine type listed twice counts once")
			assert.Equal(t, tc.date, info.ReleaseDate.Format("2006-01-02"))
			assert.Equal(t, tc.reboot, info.RebootRequired)
		})
	}
}

func TestParseInstallXMLRefusesWhatIsNotAnInstallXML(t *testing.T) {
	for name, data := range map[string]string{
		"not xml":    "this is not xml",
		"empty CIM":  `<CIM CIMVERSION="2.0"></CIM>`,
		"no version": strings.Replace(string(readTestdata(t, uefiFixID+".xml")), "Version 3.70", "Release 3.70", 1),
		"no machine": strings.ReplaceAll(string(readTestdata(t, uefiFixID+".xml")), "-[", "-("),
		"bad date":   strings.Replace(string(readTestdata(t, uefiFixID+".xml")), "20251030", "2025ABCD", 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseInstallXML([]byte(data))

			assert.Error(t, err)
		})
	}
}

func TestParseCIMDateKeepsTheOffsetOfTheDate(t *testing.T) {
	date, err := parseCIMDate("20250808000000.000000-300")

	require.NoError(t, err)
	assert.Equal(t, "2025-08-08", date.Format("2006-01-02"))
	assert.Equal(t, int64(1754629200), date.Unix(), "midnight at UTC-5 is 05:00 UTC")

	date, err = parseCIMDate("20250808000000.000000+060")
	require.NoError(t, err)
	assert.Equal(t, int64(1754607600), date.Unix())

	_, err = parseCIMDate("2025")
	assert.Error(t, err)
}

func TestNormalizeMachineTypes(t *testing.T) {
	normalized, err := NormalizeMachineTypes([]string{"7d2y", " 7D2X ", "7D2X"})

	require.NoError(t, err)
	assert.Equal(t, []string{"7D2X", "7D2Y"}, normalized)

	_, err = NormalizeMachineTypes(nil)
	assert.ErrorContains(t, err, "at least one machine type")

	for _, invalid := range []string{"", "7D2", "7D2XY", "7D-X", "*"} {
		_, err = NormalizeMachineTypes([]string{"7D2X", invalid})
		assert.ErrorContains(t, err, "invalid machine type", invalid)
	}
}
