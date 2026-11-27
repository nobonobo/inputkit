// Command hidprobe exercises the hid package: it lists the
// granted devices, can run the grant flow, and can open a
// device to print its layout and watch its input reports.
//
// Usage:
//
//	hidprobe                 list granted (registered) devices
//	hidprobe -candidates     list candidates matching the
//	                         filters, without registering
//	hidprobe -request        register devices matching the filters
//	hidprobe -vid 0x2e8a -pid 0x000a -request
//	hidprobe -open           open the first listed device,
//	                         print its collections, and print
//	                         input reports for a few seconds
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nobonobo/inputkit/hid"
)

func parseID(s string) uint16 {
	if s == "" {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 16)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bad id %q: %v\n", s, err)
		os.Exit(2)
	}
	return uint16(v)
}

func main() {
	vid := flag.String("vid", "", "vendor ID filter, hex (e.g. 0x2e8a)")
	pid := flag.String("pid", "", "product ID filter, hex")
	request := flag.Bool("request", false, "run the grant flow (RequestDevice) instead of listing granted devices")
	candidates := flag.Bool("candidates", false, "list candidates matching the filters, without registering them")
	open := flag.Bool("open", false, "open the first device, print its collections and input reports")
	decode := flag.Bool("decode", false, "with -open, decode reports through the device's collections and print the state")
	listen := flag.Duration("listen", 3*time.Second, "how long to watch input reports with -open")
	flag.Parse()

	var filters []hid.Filter
	if *vid != "" || *pid != "" {
		filters = []hid.Filter{{VendorID: parseID(*vid), ProductID: parseID(*pid)}}
	}
	var devices []*hid.Device
	var err error
	switch {
	case *candidates:
		devices, err = hid.Candidates(filters)
	case *request:
		devices, err = hid.RequestDevice(filters)
	default:
		devices, err = hid.Devices()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hidprobe:", err)
		os.Exit(1)
	}

	registered := map[string]bool{}
	for _, id := range hid.RegisteredIdentities() {
		registered[id] = true
	}
	fmt.Printf("%d device(s)\n", len(devices))
	for _, d := range devices {
		mark := ""
		if registered[d.Identity()] {
			mark = "  [registered]"
		}
		fmt.Printf("- %s  %04x:%04x  %q  serial=%q  usage %04x:%04x%s\n",
			d.Identity(), d.VendorID(), d.ProductID(), d.ProductName(),
			d.SerialNumber(), d.UsagePage(), d.Usage(), mark)
	}

	if !*open {
		return
	}
	if len(devices) == 0 {
		fmt.Fprintln(os.Stderr, "hidprobe: no device to open")
		os.Exit(1)
	}
	d := devices[0]
	for _, c := range d.Collections() {
		printCollection(c, 0)
	}
	if *decode {
		dec := hid.NewDecoder(d.Collections())
		fmt.Printf("decode plan: axes=%v buttons=%v hats=%v\n", dec.AxisRefs(), dec.ButtonRefs(), dec.HatRefs())
		printed := 0
		var last string
		d.OnInputReport(func(reportID uint8, data []byte) {
			st := dec.Decode(reportID, data)
			line := fmt.Sprintf("state axis=%v buttons=%v hats=%v", st.Axis, st.Buttons, st.Hats)
			if line != last && printed < 20 {
				fmt.Println(line)
				last = line
				printed++
			}
		})
	} else {
		d.OnInputReport(func(reportID uint8, data []byte) {
			fmt.Printf("input report id=%d len=%d % x\n", reportID, len(data), data)
		})
	}
	if err := d.Open(); err != nil {
		fmt.Fprintln(os.Stderr, "hidprobe: open:", err)
		os.Exit(1)
	}
	fmt.Printf("open; listening for %s (move the device)...\n", *listen)
	time.Sleep(*listen)
	if err := d.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "hidprobe: close:", err)
		os.Exit(1)
	}
	fmt.Println("closed")
}

func printCollection(c hid.Collection, depth int) {
	indent := strings.Repeat("  ", depth)
	fmt.Printf("%scollection %04x:%04x  input %d field(s)/%dB  output %d/%dB  feature %d/%dB\n",
		indent, c.UsagePage, c.Usage,
		len(c.Inputs), c.ByteLength(hid.Input),
		len(c.Outputs), c.ByteLength(hid.Output),
		len(c.Features), c.ByteLength(hid.Feature))
	for _, f := range c.Inputs {
		fmt.Printf("%s  in  id=%d page=%04x usage=%04x range=%v off=%d size=%d count=%d logical=%d..%d null=%v\n",
			indent, f.ReportID, f.UsagePage, f.Usage, f.IsRange,
			f.BitOffset, f.BitSize, f.Count, f.LogicalMin, f.LogicalMax, f.HasNull)
	}
	for _, child := range c.Children {
		printCollection(child, depth+1)
	}
}
