package lenovo

import "encoding/xml"

// LenovoVendor implements the Vendor interface for Lenovo
type LenovoVendor struct {
	// CatalogURL is the service listing the packages of a machine type.
	CatalogURL string
	// MachineTypes are the four character machine types to mirror, such as
	// "7D2X". Lenovo lists its firmware per machine type, so there is no such
	// thing as all of it.
	MachineTypes []string
}

// LenovoCatalog is the packages of the machine types asked for.
type LenovoCatalog struct {
	Entries []*LenovoFirmwareEntry
}

// LenovoFirmwareEntry implements the FirmwareEntry interface for Lenovo
type LenovoFirmwareEntry struct {
	// Filename is the payload, which is what the CAB carries.
	Filename string
	Package  Package
	// PayloadURL, PayloadSHA1 and MetadataURL, MetadataSHA1 are the payload and
	// the InstallXML that describes it, as the catalog gives them.
	PayloadURL   string
	PayloadSHA1  string
	MetadataURL  string
	MetadataSHA1 string
	// InstallXML is the metadata file once retrieved.
	InstallXML []byte `json:"-"`
}

// searchRequest is the query the catalog service answers.
type searchRequest struct {
	IsLatest            string       `json:"IsLatest"`
	QueryType           string       `json:"QueryType"`
	SubmitterName       string       `json:"SubmitterName"`
	SubmitterVersion    string       `json:"SubmitterVersion"`
	IsIncludeData       string       `json:"IsIncludeData"`
	IsIncludeMetaData   string       `json:"IsIncludeMetaData"`
	IsIncludeRequisites string       `json:"IsIncludeRequisites"`
	SelectSupersedes    string       `json:"SelectSupersedes"`
	Category            string       `json:"Category"`
	XMLUpdateType       string       `json:"XmlUpdateType"`
	ComponentID         string       `json:"ComponentID"`
	TargetInfos         []targetInfo `json:"TargetInfos"`
	FixIDs              string       `json:"FixIds"`
}

type targetInfo struct {
	SerialNumber    string `json:"SerialNumber"`
	MachineType     string `json:"MachineType"`
	OperatingSystem string `json:"OperatingSystem"`
}

type searchResponse struct {
	ResultCode int       `json:"ResultCode"`
	Message    *string   `json:"Message"`
	Data       []Package `json:"Data"`
}

// Package is one package of the catalog.
type Package struct {
	FixID            string        `json:"FixID"`
	Type             string        `json:"Type"`
	ComponentID      string        `json:"ComponentID"`
	SupersedesFixIDs []string      `json:"SupersedesFixIDs"`
	RequisitesFixIDs []string      `json:"RequisitesFixIDs"`
	Files            []PackageFile `json:"Files"`
}

// PackageFile is one file of a package. Its hash is a SHA1.
type PackageFile struct {
	Type        string `json:"Type"`
	Description string `json:"Description"`
	URL         string `json:"URL"`
	FileHash    string `json:"FileHash"`
	Size        int64  `json:"Size"`
}

// cimDocument is the InstallXML of a package: a CIM request creating an
// IBMPSG_SystemUpdateElement, whose properties are what the package says about
// itself.
type cimDocument struct {
	XMLName  xml.Name `xml:"CIM"`
	Instance struct {
		Properties []cimProperty `xml:"PROPERTY"`
		Arrays     []cimArray    `xml:"PROPERTY.ARRAY"`
	} `xml:"MESSAGE>SIMPLEREQ>IMETHODCALL>IPARAMVALUE>INSTANCE"`
}

type cimProperty struct {
	Name  string `xml:"NAME,attr"`
	Value string `xml:"VALUE"`
}

type cimArray struct {
	Name   string   `xml:"NAME,attr"`
	Values []string `xml:"VALUE.ARRAY>VALUE"`
}
