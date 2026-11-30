package lenovo

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/premday/firmirror/pkg/lvfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGoldenAppStream(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fixID  string
		golden string
	}{
		{"UEFI", uefiFixID, "golden_uefi.xml"},
		{"XCC", xccFixID, "golden_xcc.xml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := &LenovoFirmwareEntry{
				Package:    Package{FixID: tc.fixID},
				InstallXML: readTestdata(t, tc.fixID+".xml"),
			}

			components, err := entry.ToAppstream()
			require.NoError(t, err)

			lvfs.AssertGoldenComponents(t, filepath.Join("testdata", tc.golden), components)
		})
	}
}

func TestDeviceGUIDIsTheUUIDv5OfTheRedfishInstanceID(t *testing.T) {
	guid, err := deviceGUID("UEFI", "D8E1")

	require.NoError(t, err)
	assert.Equal(t, uuid.NewSHA1(uuid.NameSpaceDNS, []byte(`REDFISH\VENDOR_Lenovo&SOFTWAREID_UEFI-D8E1-6`)).String(), guid)

	bmc, err := deviceGUID("XCC", "cdi3")
	require.NoError(t, err)
	assert.Equal(t, uuid.NewSHA1(uuid.NameSpaceDNS, []byte(`REDFISH\VENDOR_Lenovo&SOFTWAREID_BMC-CDI3-10`)).String(), bmc, "the id Lenovo's documentation shows for an XCC, in the case a BMC reports it")

	other, err := deviceGUID("XCC", "D8E1")
	require.NoError(t, err)
	assert.NotEqual(t, guid, other, "the kind of firmware is part of the identity")

	_, err = deviceGUID("LXPM", "ALL1")
	assert.Error(t, err, "a kind this vendor does not publish has no SoftwareId")
}

func TestComponentsAreKeyedOnTheKindAndTheMachineTypes(t *testing.T) {
	assert.Equal(t, componentUUID("UEFI", []string{"7D2X", "7D2Y"}), componentUUID("UEFI", []string{"7D2X", "7D2Y"}))
	assert.NotEqual(t, componentUUID("UEFI", []string{"7D2X", "7D2Y"}), componentUUID("UEFI", []string{"7D2X"}), "another set of machines is another component")
	assert.NotEqual(t, componentUUID("UEFI", []string{"7D2X"}), componentUUID("XCC", []string{"7D2X"}), "another kind of firmware is another component")
}

func TestSoftwareIDIsWhatLenovoDocumentationShows(t *testing.T) {
	id, err := softwareID("XCC", "CDI3")

	require.NoError(t, err)
	assert.Equal(t, "BMC-CDI3-10", id)
}

func TestUnsignedBuildIsAnOddMilestone(t *testing.T) {
	for build, unsigned := range map[string]bool{
		"cdi340m": false, // the build behind Version "40M-3.00"
		"d8bt68j": false,
		"d8e144c": false,
		"d8bt67j": true,
		"cdi341m": true,
		"":        false,
		"d8bt":    false,
		"d8btxxj": false,
	} {
		assert.Equal(t, unsigned, unsignedBuild(build), build)
	}
}

func TestAnUnsignedBuildPublishesNothing(t *testing.T) {
	xml := strings.Replace(string(readTestdata(t, xccFixID+".xml")), "d8bt68j", "d8bt67j", -1)
	entry := &LenovoFirmwareEntry{Package: Package{FixID: xccFixID}, InstallXML: []byte(xml)}

	components, err := entry.ToAppstream()

	require.NoError(t, err)
	assert.Empty(t, components)
}
