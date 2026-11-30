package lenovo

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// softwareIDKind is how a BMC reports the SoftwareId of a kind of firmware:
// <prefix>-<software element ID>-<number>, as in "BMC-CDI3-10" for an XCC whose
// build is cdi340m. The software element ID is the first four characters of the
// build number, which the InstallXML of a package gives ("D8BT" for d8bt68j).
type softwareIDKind struct {
	prefix string
	number int
}

// softwareIDKinds holds the kinds of firmware this vendor publishes.
//
// FIXME: the number is read as a constant of the kind, from two examples: "BMC-CDI3-10"
// in Lenovo's Redfish documentation, and "UEFI-AFE1-6" in fwupd's tests. If it
// turns out to depend on the platform too, the GUIDs below are wrong for it. The
// UEFI layout has no example from Lenovo's documentation. Both are to be checked
// against the FirmwareInventory of a real XCC.
var softwareIDKinds = map[string]softwareIDKind{
	"UEFI": {prefix: "UEFI", number: 6},
	"XCC":  {prefix: "BMC", number: 10},
}

// softwareID is the SoftwareId a BMC reports for the firmware of a kind, built
// from the software element ID of the package ("D8E1" for a SR645 UEFI).
func softwareID(category, softwareElementID string) (string, error) {
	kind, ok := softwareIDKinds[category]
	if !ok {
		return "", fmt.Errorf("no SoftwareId for the %q category", category)
	}
	return fmt.Sprintf("%s-%s-%d", kind.prefix, strings.ToUpper(softwareElementID), kind.number), nil
}

// deviceGUID is the GUID fwupd gives a Lenovo device for its SoftwareId: the
// UUIDv5, in the DNS namespace, of REDFISH\VENDOR_Lenovo&SOFTWAREID_<id>. The id
// keeps the case the BMC reports it in. fwupd adds &TYPE_UNSIGNED for a build
// with an odd milestone, which is an unsigned one: those are not published, see
// unsignedBuild.
func deviceGUID(category, softwareElementID string) (string, error) {
	id, err := softwareID(category, softwareElementID)
	if err != nil {
		return "", err
	}
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(`REDFISH\VENDOR_Lenovo&SOFTWAREID_`+id)).String(), nil
}

// unsignedBuild reports whether a build number, such as cdi340m or d8e144c, has an
// odd milestone (the two digits after the four characters of the software
// element ID), which is how fwupd tells an unsigned build.
func unsignedBuild(buildNumber string) bool {
	if len(buildNumber) < 7 {
		return false
	}
	milestone := buildNumber[4:6]
	if milestone[0] < '0' || milestone[0] > '9' || milestone[1] < '0' || milestone[1] > '9' {
		return false
	}
	return (milestone[1]-'0')%2 == 1
}
