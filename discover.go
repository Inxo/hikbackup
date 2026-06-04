package main

import (
	"encoding/xml"
	"fmt"
	"net"
	"time"
)

const sadpPort = 37020

type sadpProbe struct {
	XMLName xml.Name `xml:"Probe"`
	UUID    string   `xml:"Uuid"`
	Types   string   `xml:"Types"`
}

type sadpMatch struct {
	XMLName           xml.Name `xml:"ProbeMatch"`
	DeviceType        string   `xml:"DeviceType"`
	DeviceDescription string   `xml:"DeviceDescription"`
	DeviceSN          string   `xml:"DeviceSN"`
	CommandPort       int      `xml:"CommandPort"`
	HttpPort          int      `xml:"HttpPort"`
	IPv4Address       string   `xml:"IPv4Address"`
	IPv4SubnetMask    string   `xml:"IPv4SubnetMask"`
	IPv4Gateway       string   `xml:"IPv4Gateway"`
	MACAddress        string   `xml:"MACAddress"`
	DHCP              string   `xml:"DHCP"`
	SoftwareVersion   string   `xml:"SoftwareVersion"`
	Activated         string   `xml:"Activated"`
	DigitalChannelNum int      `xml:"DigitalChannelNum"`
}

// runDiscover sends a Hikvision SADP broadcast and prints all responding devices.
func runDiscover(timeout time.Duration) error {
	probe := sadpProbe{UUID: newUUID(), Types: "inquiry"}
	body, err := xml.MarshalIndent(probe, "", "  ")
	if err != nil {
		return err
	}
	payload := append([]byte(xml.Header), body...)

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return fmt.Errorf("listen udp: %w", err)
	}
	defer conn.Close()

	// Send to every interface broadcast address so it works on macOS too.
	sent := 0
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.To4() == nil {
				continue
			}
			bc := &net.UDPAddr{IP: broadcastIP(ipNet), Port: sadpPort}
			if _, werr := conn.WriteToUDP(payload, bc); werr == nil {
				sent++
			}
		}
	}
	if sent == 0 {
		// Last-resort: limited broadcast
		conn.WriteToUDP(payload, &net.UDPAddr{IP: net.IPv4bcast, Port: sadpPort}) //nolint:errcheck
	}

	fmt.Printf("Scanning for Hikvision devices (%.0fs timeout)…\n\n", timeout.Seconds())
	conn.SetDeadline(time.Now().Add(timeout)) //nolint:errcheck

	buf := make([]byte, 8192)
	seen := make(map[string]bool)
	found := 0

	for {
		n, _, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			break // deadline reached
		}

		var m sadpMatch
		if err := xml.Unmarshal(buf[:n], &m); err != nil || m.IPv4Address == "" {
			continue
		}
		key := m.DeviceSN
		if key == "" {
			key = m.IPv4Address
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		found++

		httpPort := m.HttpPort
		if httpPort == 0 {
			httpPort = 80
		}

		fmt.Printf("─── Device #%d ───────────────────────────\n", found)
		fmt.Printf("  URL:      http://%s:%d\n", m.IPv4Address, httpPort)
		fmt.Printf("  Type:     %s — %s\n", m.DeviceType, m.DeviceDescription)
		fmt.Printf("  Serial:   %s\n", m.DeviceSN)
		fmt.Printf("  MAC:      %s\n", m.MACAddress)
		fmt.Printf("  Firmware: %s\n", m.SoftwareVersion)
		fmt.Printf("  DHCP:     %s   Gateway: %s\n", m.DHCP, m.IPv4Gateway)
		if m.DigitalChannelNum > 0 {
			fmt.Printf("  Channels: %d\n", m.DigitalChannelNum)
		}
		fmt.Printf("  Active:   %s\n", m.Activated)
		fmt.Println()
	}

	if found == 0 {
		fmt.Println("No Hikvision devices found.")
		fmt.Println()
		fmt.Println("Possible reasons:")
		fmt.Println("  • NVR is on a different network/VLAN")
		fmt.Println("  • AP Isolation is enabled on your router (blocks device-to-device traffic)")
		fmt.Println("  • NVR is powered off")
	} else {
		fmt.Printf("Found %d device(s).\n", found)
		fmt.Println()
		fmt.Println("Tip: copy the URL above into your config.json as \"host\" and \"port\".")
	}
	return nil
}

func broadcastIP(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	bc := make(net.IP, 4)
	for i := range bc {
		bc[i] = ip[i] | ^n.Mask[i]
	}
	return bc
}
