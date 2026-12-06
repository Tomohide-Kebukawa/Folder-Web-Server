package internal

import (
	"encoding/base64"
	"encoding/xml"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	dlnaPath              = "/.dlna/"
	dlnaName              = "Folder Web Server"
	mediaServerType       = "urn:schemas-upnp-org:device:MediaServer:1"
	contentDirectoryType  = "urn:schemas-upnp-org:service:ContentDirectory:1"
	connectionManagerType = "urn:schemas-upnp-org:service:ConnectionManager:1"
)

type dlnaServer struct {
	folders map[string]string
	ignores []string
	udn     string
}

// StartDLNA registers the media server on the existing HTTP listener and starts SSDP discovery.
func StartDLNA(mux *http.ServeMux, port int, folders map[string]string, ignores []string) {
	host, _ := os.Hostname()
	id := uuid.NewSHA1(uuid.NameSpaceDNS, []byte(host+"/FolderWebServer/"+strconv.Itoa(port)))
	s := &dlnaServer{folders: folders, ignores: ignores, udn: "uuid:" + id.String()}

	mux.HandleFunc("GET "+dlnaPath+"device.xml", s.describe)
	for _, service := range dlnaServices {
		mux.HandleFunc("GET "+dlnaPath+service.name+".xml", service.describe)
		mux.HandleFunc("POST "+dlnaPath+service.name+"/control", func(w http.ResponseWriter, r *http.Request) {
			s.control(w, r, service)
		})
	}
	mux.HandleFunc("GET "+dlnaPath+"media/{id}", s.stream)
	s.startDiscovery(port)
}

type dlnaResource struct {
	Protocol string `xml:"protocolInfo,attr"`
	Size     int64  `xml:"size,attr"`
	URL      string `xml:",chardata"`
}

type dlnaObject struct {
	XMLName    xml.Name
	ID         string        `xml:"id,attr"`
	ParentID   string        `xml:"parentID,attr"`
	Restricted int           `xml:"restricted,attr"`
	Title      string        `xml:"dc:title"`
	Class      string        `xml:"upnp:class"`
	Resource   *dlnaResource `xml:"res,omitempty"`
}

type dlnaListing struct {
	XMLName xml.Name     `xml:"DIDL-Lite"`
	NS      string       `xml:"xmlns,attr"`
	DC      string       `xml:"xmlns:dc,attr"`
	UPnP    string       `xml:"xmlns:upnp,attr"`
	Objects []dlnaObject `xml:",any"`
}

func dlnaID(name string) string {
	if name == "" {
		return "0"
	}
	return base64.RawURLEncoding.EncodeToString([]byte(name))
}

func dlnaEntry(name string, info os.FileInfo, baseURL string) dlnaObject {
	parent, title := "-1", dlnaName
	if name != "" {
		if separator := strings.LastIndexByte(name, '/'); separator >= 0 {
			parent, title = dlnaID(name[:separator]), name[separator+1:]
		} else {
			parent, title = "0", name
		}
	}
	object := dlnaObject{
		XMLName: xml.Name{Local: "container"}, ID: dlnaID(name), ParentID: parent,
		Restricted: 1, Title: title, Class: "object.container.storageFolder",
	}
	if info != nil && !info.IsDir() {
		object.XMLName.Local = "item"
		object.Class = "object.item.videoItem"
		object.Resource = &dlnaResource{
			Protocol: "http-get:*:" + movieMIME(title) + ":*",
			Size:     info.Size(), URL: baseURL + dlnaPath + "media/" + object.ID,
		}
	}
	return object
}

func dlnaVisible(info os.FileInfo) bool {
	return info.IsDir() || (info.Mode().IsRegular() && IsMovieFile(info.Name()))
}

// Open the same logical object for Browse and streaming, confined to its configured root.
// Reject hidden entries and links at every level so an object ID cannot bypass the listing.
func (s *dlnaServer) open(id string) (string, *os.File, os.FileInfo, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || len(raw) == 0 || dlnaID(string(raw)) != id {
		return "", nil, nil, os.ErrNotExist
	}
	name := string(raw)
	folder, relative, _ := strings.Cut(name, "/")
	path, ok := s.folders[folder]
	if !ok {
		return "", nil, nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return "", nil, nil, err
	}
	defer root.Close()

	if relative == "" {
		if name != folder {
			return "", nil, nil, os.ErrNotExist
		}
		relative = "."
	} else {
		current := ""
		for _, part := range strings.Split(relative, "/") {
			if ignored, _ := isIgnored(part, s.ignores); part == "" || ignored {
				return "", nil, nil, os.ErrNotExist
			}
			current = filepath.Join(current, part)
			info, err := root.Lstat(current)
			if err != nil || !dlnaVisible(info) {
				return "", nil, nil, os.ErrNotExist
			}
		}
	}
	file, err := root.Open(relative)
	if err != nil {
		return "", nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !dlnaVisible(info) {
		file.Close()
		return "", nil, nil, os.ErrNotExist
	}
	return name, file, info, nil
}

func (s *dlnaServer) browse(r *http.Request, b browseRequest) ([]dlnaObject, int, int) {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return nil, 0, 501
	}
	baseURL := (&url.URL{Scheme: "http", Host: addr.String()}).String()

	var objects []dlnaObject
	switch b.Flag {
	case "BrowseMetadata", "BrowseDirectChildren":
	default:
		return nil, 0, 402
	}
	if b.Sort != "" && b.Sort != "+dc:title" && b.Sort != "-dc:title" {
		return nil, 0, 709
	}
	switch {
	case b.ObjectID == "0" && b.Flag == "BrowseMetadata":
		objects = append(objects, dlnaEntry("", nil, baseURL))
	case b.ObjectID == "0":
		for name, path := range s.folders {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				objects = append(objects, dlnaEntry(name, info, baseURL))
			}
		}
	default:
		name, file, info, err := s.open(b.ObjectID)
		if err != nil {
			return nil, 0, 701
		}
		defer file.Close()
		if b.Flag == "BrowseMetadata" {
			objects = append(objects, dlnaEntry(name, info, baseURL))
			break
		}
		if !info.IsDir() {
			return nil, 0, 710
		}
		entries, err := file.ReadDir(-1)
		if err != nil {
			return nil, 0, 501
		}
		for _, entry := range entries {
			if ignored, _ := isIgnored(entry.Name(), s.ignores); ignored {
				continue
			}
			if info, err := entry.Info(); err == nil && dlnaVisible(info) {
				objects = append(objects, dlnaEntry(name+"/"+entry.Name(), info, baseURL))
			}
		}
	}
	sort.Slice(objects, func(i, j int) bool {
		a, bTitle := objects[i].Title, objects[j].Title
		x, y := strings.ToLower(a), strings.ToLower(bTitle)
		if x == y {
			x, y = a, bTitle
		}
		if b.Sort == "-dc:title" {
			return x > y
		}
		return x < y
	})
	total := len(objects)
	if b.Flag == "BrowseDirectChildren" {
		start := int(min(uint64(b.Start), uint64(total)))
		end := total
		if b.Count > 0 {
			end = start + int(min(uint64(b.Count), uint64(total-start)))
		}
		objects = objects[start:end]
	}
	return objects, total, 0
}

func (s *dlnaServer) stream(w http.ResponseWriter, r *http.Request) {
	name, file, info, err := s.open(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	if info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", movieMIME(name))
	w.Header().Set("transferMode.dlna.org", "Streaming")
	if r.Header.Get("getcontentFeatures.dlna.org") == "1" {
		w.Header().Set("contentFeatures.dlna.org", "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}
