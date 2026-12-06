package internal

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"net"
	"net/textproto"
	"strconv"
	"strings"
)

var ssdpGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}

func (s *dlnaServer) startDiscovery(port int) {
	interfaces, err := net.Interfaces()
	if err != nil {
		log.Printf("DLNA: SSDP interfaces: %v", err)
		return
	}

	listening := false
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast ||
			iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		var subnets []*net.IPNet
		for _, address := range addresses {
			if subnet, ok := address.(*net.IPNet); ok && subnet.IP.To4() != nil {
				subnets = append(subnets, subnet)
			}
		}
		if len(subnets) == 0 {
			continue
		}
		conn, err := net.ListenMulticastUDP("udp4", &iface, ssdpGroup)
		if err != nil {
			log.Printf("DLNA: SSDP on %s: %v", iface.Name, err)
			continue
		}
		listening = true
		go s.answerDiscovery(conn, subnets, port)
	}
	if !listening {
		log.Print("DLNA: no IPv4 multicast interface available for SSDP")
	}
}

func (s *dlnaServer) answerDiscovery(conn *net.UDPConn, subnets []*net.IPNet, port int) {
	defer conn.Close()
	targets := []string{"upnp:rootdevice", s.udn, mediaServerType, contentDirectoryType, connectionManagerType}
	buffer := make([]byte, 4096)
	for {
		n, peer, err := conn.ReadFromUDP(buffer)
		if err != nil {
			log.Printf("DLNA: SSDP read: %v", err)
			return
		}
		var localIP net.IP
		for _, subnet := range subnets {
			if subnet.Contains(peer.IP) {
				localIP = subnet.IP
				break
			}
		}
		if localIP == nil {
			continue
		}
		request := textproto.NewReader(bufio.NewReader(bytes.NewReader(buffer[:n])))
		line, err := request.ReadLine()
		if err != nil || line != "M-SEARCH * HTTP/1.1" {
			continue
		}
		headers, err := request.ReadMIMEHeader()
		if err != nil || !strings.EqualFold(headers.Get("MAN"), "\"ssdp:discover\"") {
			continue
		}
		st := headers.Get("ST")
		location := "http://" + net.JoinHostPort(localIP.String(), strconv.Itoa(port)) + dlnaPath + "device.xml"
		for _, target := range targets {
			if st != target && st != "ssdp:all" {
				continue
			}
			usn := s.udn
			if target != s.udn {
				usn += "::" + target
			}
			response := fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=1800\r\nEXT:\r\nLOCATION: %s\r\nSERVER: macOS/1.0 UPnP/1.0 FolderWebServer/1.0\r\nST: %s\r\nUSN: %s\r\n\r\n", location, target, usn)
			if _, err := conn.WriteToUDP([]byte(response), peer); err != nil {
				log.Printf("DLNA: SSDP response: %v", err)
			}
		}
	}
}
