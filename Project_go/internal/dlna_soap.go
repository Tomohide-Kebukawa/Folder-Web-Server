package internal

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type dlnaArgument struct {
	Name      string `xml:"name"`
	Direction string `xml:"direction"`
	State     string `xml:"relatedStateVariable"`
}

type dlnaAction struct {
	Name      string         `xml:"name"`
	Arguments []dlnaArgument `xml:"argumentList>argument"`
}

type dlnaState struct {
	Events string `xml:"sendEvents,attr"`
	Name   string `xml:"name"`
	Type   string `xml:"dataType"`
}

type dlnaService struct {
	name, kind, serviceID string
	actions               []dlnaAction
	states                []dlnaState
}

var dlnaServices = []dlnaService{
	{
		name: "content", kind: contentDirectoryType, serviceID: "ContentDirectory",
		actions: []dlnaAction{
			{"Browse", []dlnaArgument{
				{"ObjectID", "in", "A_ARG_TYPE_ObjectID"},
				{"BrowseFlag", "in", "A_ARG_TYPE_BrowseFlag"},
				{"Filter", "in", "A_ARG_TYPE_Filter"},
				{"StartingIndex", "in", "A_ARG_TYPE_Index"},
				{"RequestedCount", "in", "A_ARG_TYPE_Count"},
				{"SortCriteria", "in", "A_ARG_TYPE_SortCriteria"},
				{"Result", "out", "A_ARG_TYPE_Result"},
				{"NumberReturned", "out", "A_ARG_TYPE_Count"},
				{"TotalMatches", "out", "A_ARG_TYPE_Count"},
				{"UpdateID", "out", "A_ARG_TYPE_UpdateID"},
			}},
			{"GetSearchCapabilities", []dlnaArgument{{"SearchCaps", "out", "SearchCapabilities"}}},
			{"GetSortCapabilities", []dlnaArgument{{"SortCaps", "out", "SortCapabilities"}}},
			{"GetSystemUpdateID", []dlnaArgument{{"Id", "out", "SystemUpdateID"}}},
		},
		states: []dlnaState{
			{"no", "A_ARG_TYPE_ObjectID", "string"},
			{"no", "A_ARG_TYPE_BrowseFlag", "string"},
			{"no", "A_ARG_TYPE_Filter", "string"},
			{"no", "A_ARG_TYPE_Index", "ui4"},
			{"no", "A_ARG_TYPE_Count", "ui4"},
			{"no", "A_ARG_TYPE_SortCriteria", "string"},
			{"no", "A_ARG_TYPE_Result", "string"},
			{"no", "A_ARG_TYPE_UpdateID", "ui4"},
			{"no", "SearchCapabilities", "string"},
			{"no", "SortCapabilities", "string"},
			{"no", "SystemUpdateID", "ui4"},
		},
	},
	{
		name: "connection", kind: connectionManagerType, serviceID: "ConnectionManager",
		actions: []dlnaAction{
			{"GetProtocolInfo", []dlnaArgument{{"Source", "out", "SourceProtocolInfo"}, {"Sink", "out", "SinkProtocolInfo"}}},
		},
		states: []dlnaState{
			{"no", "SourceProtocolInfo", "string"},
			{"no", "SinkProtocolInfo", "string"},
		},
	},
}

type dlnaVersion struct {
	Major int `xml:"major"`
	Minor int `xml:"minor"`
}

func (service dlnaService) describe(w http.ResponseWriter, r *http.Request) {
	writeDLNAXML(w, http.StatusOK, struct {
		XMLName xml.Name     `xml:"scpd"`
		NS      string       `xml:"xmlns,attr"`
		Version dlnaVersion  `xml:"specVersion"`
		Actions []dlnaAction `xml:"actionList>action"`
		States  []dlnaState  `xml:"serviceStateTable>stateVariable"`
	}{NS: "urn:schemas-upnp-org:service-1-0", Version: dlnaVersion{Major: 1}, Actions: service.actions, States: service.states})
}

func (s *dlnaServer) describe(w http.ResponseWriter, r *http.Request) {
	type serviceDescription struct {
		Type    string `xml:"serviceType"`
		ID      string `xml:"serviceId"`
		SCPD    string `xml:"SCPDURL"`
		Control string `xml:"controlURL"`
		Event   string `xml:"eventSubURL"`
	}
	var services []serviceDescription
	for _, service := range dlnaServices {
		path := dlnaPath + service.name
		services = append(services, serviceDescription{service.kind, "urn:upnp-org:serviceId:" + service.serviceID, path + ".xml", path + "/control", ""})
	}
	writeDLNAXML(w, http.StatusOK, struct {
		XMLName      xml.Name             `xml:"root"`
		NS           string               `xml:"xmlns,attr"`
		Version      dlnaVersion          `xml:"specVersion"`
		Type         string               `xml:"device>deviceType"`
		Name         string               `xml:"device>friendlyName"`
		Manufacturer string               `xml:"device>manufacturer"`
		Model        string               `xml:"device>modelName"`
		UDN          string               `xml:"device>UDN"`
		Services     []serviceDescription `xml:"device>serviceList>service"`
	}{
		NS: "urn:schemas-upnp-org:device-1-0", Version: dlnaVersion{Major: 1}, Type: mediaServerType,
		Name: dlnaName, Manufacturer: dlnaName, Model: dlnaName, UDN: s.udn, Services: services,
	})
}

type browseRequest struct {
	ObjectID string `xml:"ObjectID"`
	Flag     string `xml:"BrowseFlag"`
	Start    uint32 `xml:"StartingIndex"`
	Count    uint32 `xml:"RequestedCount"`
	Sort     string `xml:"SortCriteria"`
}

type dlnaValue struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}

type dlnaResponse struct {
	XMLName xml.Name
	NS      string      `xml:"xmlns:u,attr"`
	Values  []dlnaValue `xml:",any"`
}

func (s *dlnaServer) control(w http.ResponseWriter, r *http.Request, service dlnaService) {
	var request struct {
		XMLName xml.Name `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
		Body    struct {
			Action struct {
				XMLName xml.Name
				browseRequest
			} `xml:",any"`
		} `xml:"Body"`
	}
	decoder := xml.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&request); err != nil {
		dlnaFault(w, 402, "Invalid Args")
		return
	}
	action := request.Body.Action.XMLName.Local
	if request.Body.Action.XMLName.Space != service.kind ||
		strings.Trim(r.Header.Get("SOAPAction"), "\"") != service.kind+"#"+action {
		dlnaFault(w, 401, "Invalid Action")
		return
	}
	response := dlnaResponse{XMLName: xml.Name{Local: "u:" + action + "Response"}, NS: service.kind}
	add := func(name, value string) {
		response.Values = append(response.Values, dlnaValue{xml.Name{Local: name}, value})
	}
	switch service.name + "/" + action {
	case "content/Browse":
		if request.Body.Action.ObjectID == "" {
			dlnaFault(w, 402, "Invalid Args")
			return
		}
		objects, total, code := s.browse(r, request.Body.Action.browseRequest)
		if code != 0 {
			message := map[int]string{402: "Invalid Args", 501: "Action Failed", 701: "No Such Object", 709: "Unsupported Sort Criteria", 710: "No Such Container"}
			dlnaFault(w, code, message[code])
			return
		}
		result, err := xml.Marshal(dlnaListing{
			NS: "urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/", DC: "http://purl.org/dc/elements/1.1/",
			UPnP: "urn:schemas-upnp-org:metadata-1-0/upnp/", Objects: objects,
		})
		if err != nil {
			dlnaFault(w, 501, "Action Failed")
			return
		}
		add("Result", string(result))
		add("NumberReturned", strconv.Itoa(len(objects)))
		add("TotalMatches", strconv.Itoa(total))
		add("UpdateID", "0")
	case "content/GetSearchCapabilities":
		add("SearchCaps", "")
	case "content/GetSortCapabilities":
		add("SortCaps", "dc:title")
	case "content/GetSystemUpdateID":
		add("Id", "0")
	case "connection/GetProtocolInfo":
		protocols := make([]string, 0, len(movieMIMETypes))
		for _, mimeType := range movieMIMETypes {
			protocols = append(protocols, "http-get:*:"+mimeType+":*")
		}
		sort.Strings(protocols)
		add("Source", strings.Join(protocols, ","))
		add("Sink", "")
	default:
		dlnaFault(w, 401, "Invalid Action")
		return
	}
	writeSOAP(w, http.StatusOK, response)
}

func dlnaFault(w http.ResponseWriter, code int, message string) {
	writeSOAP(w, http.StatusInternalServerError, struct {
		XMLName xml.Name `xml:"s:Fault"`
		Code    string   `xml:"faultcode"`
		Message string   `xml:"faultstring"`
		Detail  struct {
			NS      string `xml:"xmlns,attr"`
			Code    int    `xml:"errorCode"`
			Message string `xml:"errorDescription"`
		} `xml:"detail>UPnPError"`
	}{
		Code: "s:Client", Message: "UPnPError",
		Detail: struct {
			NS      string `xml:"xmlns,attr"`
			Code    int    `xml:"errorCode"`
			Message string `xml:"errorDescription"`
		}{"urn:schemas-upnp-org:control-1-0", code, message},
	})
}

func writeSOAP(w http.ResponseWriter, status int, body any) {
	writeDLNAXML(w, status, struct {
		XMLName  xml.Name `xml:"s:Envelope"`
		NS       string   `xml:"xmlns:s,attr"`
		Encoding string   `xml:"s:encodingStyle,attr"`
		Body     any      `xml:"s:Body"`
	}{NS: "http://schemas.xmlsoap.org/soap/envelope/", Encoding: "http://schemas.xmlsoap.org/soap/encoding/", Body: struct {
		Value any `xml:",any"`
	}{body}})
}

func writeDLNAXML(w http.ResponseWriter, status int, value any) {
	body, err := xml.Marshal(value)
	if err != nil {
		http.Error(w, "XML encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, "%s%s", xml.Header, body)
}
