//go:build windows

package hid

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows backend, in pure Go on top of hid.dll and
// setupapi.dll (no cgo, no hidapi), shaped after WebHID:
//
//   - Devices are enumerated as live objects carrying the
//     metadata and layout (built from hid.dll's preparsed
//     caps, the Windows counterpart of WebHID collections).
//   - The grant registry in hid.go plays the role of the
//     browser's stored grants: Devices returns registered
//     devices only, RequestDevice registers filter matches.
//     Which candidates the user picks is the app's UI job.
//   - Input runs on a read goroutine using overlapped I/O,
//     so Close can cancel a pending read via CancelIoEx.
//
// Two Windows facts shape the details: hid.dll never
// exposes raw descriptor bytes (preparsed caps instead),
// and mice / keyboards cannot be opened read/write (the OS
// claims them), so Open fails for them, as in WebHID where
// they never appear at all.

var (
	hidDLL      = windows.NewLazySystemDLL("hid.dll")
	setupapiDLL = windows.NewLazySystemDLL("setupapi.dll")

	procHidDGetHidGuid            = hidDLL.NewProc("HidD_GetHidGuid")
	procHidDGetAttributes         = hidDLL.NewProc("HidD_GetAttributes")
	procHidDGetSerialNumberString = hidDLL.NewProc("HidD_GetSerialNumberString")
	procHidDGetManufacturerString = hidDLL.NewProc("HidD_GetManufacturerString")
	procHidDGetProductString      = hidDLL.NewProc("HidD_GetProductString")
	procHidDGetPreparsedData      = hidDLL.NewProc("HidD_GetPreparsedData")
	procHidDFreePreparsedData     = hidDLL.NewProc("HidD_FreePreparsedData")
	procHidDGetFeature            = hidDLL.NewProc("HidD_GetFeature")
	procHidDSetFeature            = hidDLL.NewProc("HidD_SetFeature")
	procHidPGetCaps               = hidDLL.NewProc("HidP_GetCaps")
	procHidPGetButtonCaps         = hidDLL.NewProc("HidP_GetButtonCaps")
	procHidPGetValueCaps          = hidDLL.NewProc("HidP_GetValueCaps")

	procSetupDiGetClassDevs             = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInterfaces     = setupapiDLL.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceInterfaceDetail = setupapiDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDeviceInfoList    = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")
)

const (
	digcfPresent         = 0x00000002
	digcfDeviceInterface = 0x00000010

	hidpStatusSuccess = 0x00110000

	reportTypeInput   = 0
	reportTypeOutput  = 1
	reportTypeFeature = 2
)

type hiddAttributes struct {
	Size          uint32
	VendorID      uint16
	ProductID     uint16
	VersionNumber uint16
}

type hidpCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	_                         [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

// hidpButtonCaps mirrors HIDP_BUTTON_CAPS (72 bytes). The
// trailing union is read as the Range layout; when IsRange
// is 0 only the first member (Usage) is meaningful.
type hidpButtonCaps struct {
	UsagePage         uint16
	ReportID          uint8
	IsAlias           uint8
	BitField          uint16
	LinkCollection    uint16
	LinkUsage         uint16
	LinkUsagePage     uint16
	IsRange           uint8
	IsStringRange     uint8
	IsDesignatorRange uint8
	IsAbsolute        uint8
	_                 [10]uint32
	UsageMin          uint16
	UsageMax          uint16
	StringMin         uint16
	StringMax         uint16
	DesignatorMin     uint16
	DesignatorMax     uint16
	DataIndexMin      uint16
	DataIndexMax      uint16
}

// hidpValueCaps mirrors HIDP_VALUE_CAPS (72 bytes).
type hidpValueCaps struct {
	UsagePage         uint16
	ReportID          uint8
	IsAlias           uint8
	BitField          uint16
	LinkCollection    uint16
	LinkUsage         uint16
	LinkUsagePage     uint16
	IsRange           uint8
	IsStringRange     uint8
	IsDesignatorRange uint8
	IsAbsolute        uint8
	HasNull           uint8
	_                 uint8
	BitSize           uint16
	ReportCount       uint16
	_                 [5]uint16
	UnitsExp          uint32
	Units             uint32
	LogicalMin        int32
	LogicalMax        int32
	PhysicalMin       int32
	PhysicalMax       int32
	UsageMin          uint16
	UsageMax          uint16
	StringMin         uint16
	StringMax         uint16
	DesignatorMin     uint16
	DesignatorMax     uint16
	DataIndexMin      uint16
	DataIndexMax      uint16
}

type spDeviceInterfaceData struct {
	CBSize             uint32
	InterfaceClassGUID windows.GUID
	Flags              uint32
	Reserved           uintptr
}

type spDeviceInterfaceDetailData struct {
	CBSize     uint32
	DevicePath [1]uint16
}

// Devices returns the registered devices that are
// currently connected.
func Devices() ([]*Device, error) {
	present, err := enumeratePresent()
	if err != nil {
		return nil, err
	}
	var out []*Device
	for _, d := range present {
		if isRegistered(d.identity) {
			out = append(out, d)
		}
	}
	return out, nil
}

// Candidates lists the connected devices matching any of
// the filters, without registering them. An app with its
// own picker shows these and registers the chosen device
// with Device.Register.
func Candidates(filters []Filter) ([]*Device, error) {
	present, err := enumeratePresent()
	if err != nil {
		return nil, err
	}
	var out []*Device
	for _, d := range present {
		if matchesFilters(filters, d.vendorID, d.productID, d.usagePage, d.usage) {
			out = append(out, d)
		}
	}
	return out, nil
}

// RequestDevice registers the connected devices matching
// any of the filters and returns them. Unlike the web
// picker, nothing here asks the user: narrowing by filter
// (and forgetting mistakes with Device.Forget) is the
// app's side of the flow. It is the one-shot form of
// Candidates plus Device.Register.
func RequestDevice(filters []Filter) ([]*Device, error) {
	out, err := Candidates(filters)
	if err != nil {
		return nil, err
	}
	for _, d := range out {
		d.Register()
	}
	return out, nil
}

// enumeratePresent lists every HID device interface
// currently present, as live Device objects.
func enumeratePresent() ([]*Device, error) {
	var hidGUID windows.GUID
	procHidDGetHidGuid.Call(uintptr(unsafe.Pointer(&hidGUID)))

	set, _, err := procSetupDiGetClassDevs.Call(
		uintptr(unsafe.Pointer(&hidGUID)), 0, 0,
		uintptr(digcfPresent|digcfDeviceInterface))
	if set == uintptr(windows.InvalidHandle) {
		return nil, fmt.Errorf("hid: SetupDiGetClassDevs: %w", err)
	}
	defer procSetupDiDestroyDeviceInfoList.Call(set)

	var devices []*Device
	for index := 0; ; index++ {
		var iface spDeviceInterfaceData
		iface.CBSize = uint32(unsafe.Sizeof(iface))
		ret, _, _ := procSetupDiEnumDeviceInterfaces.Call(
			set, 0, uintptr(unsafe.Pointer(&hidGUID)), uintptr(index),
			uintptr(unsafe.Pointer(&iface)))
		if ret == 0 {
			break
		}
		path, err := deviceInterfacePath(set, &iface)
		if err != nil {
			continue
		}
		if device, ok := queryDevice(path); ok {
			devices = append(devices, device)
		}
	}
	assignIdentities(devices)
	return devices, nil
}

func deviceInterfacePath(set uintptr, iface *spDeviceInterfaceData) (string, error) {
	var size uint32
	procSetupDiGetDeviceInterfaceDetail.Call(
		set, uintptr(unsafe.Pointer(iface)), 0, 0,
		uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return "", fmt.Errorf("hid: SetupDiGetDeviceInterfaceDetail returned no size")
	}
	buf := make([]byte, size)
	detail := (*spDeviceInterfaceDetailData)(unsafe.Pointer(&buf[0]))
	detail.CBSize = uint32(unsafe.Sizeof(*detail))
	ret, _, err := procSetupDiGetDeviceInterfaceDetail.Call(
		set, uintptr(unsafe.Pointer(iface)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(size),
		uintptr(unsafe.Pointer(&size)), 0)
	if ret == 0 {
		return "", fmt.Errorf("hid: SetupDiGetDeviceInterfaceDetail: %w", err)
	}
	chars := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), (len(buf)-4)/2)
	return windows.UTF16ToString(chars), nil
}

// queryDevice opens a device path with no access rights and
// reads its metadata and layout. Devices that refuse even
// that are skipped silently: enumeration is best-effort.
func queryDevice(path string) (*Device, bool) {
	handle, err := openHandle(path, 0, 0)
	if err != nil {
		return nil, false
	}
	defer windows.CloseHandle(handle)

	var attrs hiddAttributes
	attrs.Size = uint32(unsafe.Sizeof(attrs))
	ret, _, _ := procHidDGetAttributes.Call(
		uintptr(handle), uintptr(unsafe.Pointer(&attrs)))
	if ret == 0 {
		return nil, false
	}
	os := &deviceOS{path: path}
	device := &Device{
		os:           os,
		vendorID:     attrs.VendorID,
		productID:    attrs.ProductID,
		release:      attrs.VersionNumber,
		serial:       hidString(handle, procHidDGetSerialNumberString),
		manufacturer: hidString(handle, procHidDGetManufacturerString),
		product:      hidString(handle, procHidDGetProductString),
	}
	if layout, summary, err := deviceLayout(handle); err == nil {
		device.usagePage = summary.UsagePage
		device.usage = summary.Usage
		os.layout = layout
		os.inputLen = int(summary.InputReportByteLength)
		os.outputLen = int(summary.OutputReportByteLength)
		os.featureLen = int(summary.FeatureReportByteLength)
	}
	device.connected = true
	device.disc = interfaceSegment(path)
	os.owner = device
	return device, true
}

// interfaceSegment extracts the interface segment of a
// device interface path (\\?\hid#<interface>#<instance>#{guid},
// where the interface segment looks like
// "vid_2e8a&pid_000a&mi_02"). Unlike the instance
// segment, it names the model and the interface, not
// the port the device is plugged into, so it serves as
// the identity discriminator for serial-less devices:
// replugging into a different port keeps the identity.
func interfaceSegment(path string) string {
	parts := strings.Split(path, "#")
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

func hidString(handle windows.Handle, proc *windows.LazyProc) string {
	buf := make([]uint16, 256)
	ret, _, _ := proc.Call(
		uintptr(handle), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2))
	if ret == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// deviceLayout reads the preparsed caps and builds the
// flat Windows layout: one collection, fields per report
// kind. Field order within a kind follows the caps arrays
// (values first, then buttons); bit offsets are
// accumulated in that order, per report ID.
func deviceLayout(handle windows.Handle) ([]Collection, hidpCaps, error) {
	var preparsed uintptr
	ret, _, _ := procHidDGetPreparsedData.Call(
		uintptr(handle), uintptr(unsafe.Pointer(&preparsed)))
	if ret == 0 {
		return nil, hidpCaps{}, fmt.Errorf("hid: HidD_GetPreparsedData failed")
	}
	defer procHidDFreePreparsedData.Call(preparsed)

	var summary hidpCaps
	status, _, _ := procHidPGetCaps.Call(
		preparsed, uintptr(unsafe.Pointer(&summary)))
	if int32(status) != hidpStatusSuccess {
		return nil, hidpCaps{}, fmt.Errorf("hid: HidP_GetCaps status %#x", status)
	}

	collection := Collection{UsagePage: summary.UsagePage, Usage: summary.Usage}
	kinds := []struct {
		reportType  uintptr
		buttonCount uint16
		valueCount  uint16
		set         func([]Field)
	}{
		{reportTypeInput, summary.NumberInputButtonCaps, summary.NumberInputValueCaps,
			func(f []Field) { collection.Inputs = f }},
		{reportTypeOutput, summary.NumberOutputButtonCaps, summary.NumberOutputValueCaps,
			func(f []Field) { collection.Outputs = f }},
		{reportTypeFeature, summary.NumberFeatureButtonCaps, summary.NumberFeatureValueCaps,
			func(f []Field) { collection.Features = f }},
	}
	for _, kind := range kinds {
		fields, err := kindFields(preparsed, kind.reportType,
			int(kind.buttonCount), int(kind.valueCount))
		if err != nil {
			return nil, hidpCaps{}, err
		}
		kind.set(fields)
	}
	return []Collection{collection}, summary, nil
}

func kindFields(preparsed uintptr, reportType uintptr, buttonCount, valueCount int) ([]Field, error) {
	offsets := map[uint8]int{}
	var fields []Field

	if valueCount > 0 {
		caps := make([]hidpValueCaps, valueCount)
		length := uint16(valueCount)
		status, _, _ := procHidPGetValueCaps.Call(
			reportType, uintptr(unsafe.Pointer(&caps[0])),
			uintptr(unsafe.Pointer(&length)), preparsed)
		if int32(status) != hidpStatusSuccess {
			return nil, fmt.Errorf("hid: HidP_GetValueCaps status %#x", status)
		}
		for _, c := range caps[:length] {
			field := Field{
				ReportID:   c.ReportID,
				UsagePage:  c.UsagePage,
				BitOffset:  offsets[c.ReportID],
				BitSize:    int(c.BitSize),
				Count:      int(c.ReportCount),
				LogicalMin: c.LogicalMin,
				LogicalMax: c.LogicalMax,
				HasNull:    c.HasNull != 0,
			}
			if c.IsRange != 0 {
				field.IsRange = true
				field.UsageMin, field.UsageMax = c.UsageMin, c.UsageMax
				field.Usage = c.UsageMin
			} else {
				field.Usage = c.UsageMin
			}
			offsets[c.ReportID] += field.BitSize * field.Count
			fields = append(fields, field)
		}
	}

	if buttonCount > 0 {
		caps := make([]hidpButtonCaps, buttonCount)
		length := uint16(buttonCount)
		status, _, _ := procHidPGetButtonCaps.Call(
			reportType, uintptr(unsafe.Pointer(&caps[0])),
			uintptr(unsafe.Pointer(&length)), preparsed)
		if int32(status) != hidpStatusSuccess {
			return nil, fmt.Errorf("hid: HidP_GetButtonCaps status %#x", status)
		}
		for _, c := range caps[:length] {
			field := Field{
				ReportID:  c.ReportID,
				UsagePage: c.UsagePage,
				BitOffset: offsets[c.ReportID],
				BitSize:   1,
			}
			if c.IsRange != 0 {
				field.IsRange = true
				field.UsageMin, field.UsageMax = c.UsageMin, c.UsageMax
				field.Usage = c.UsageMin
				field.Count = int(c.UsageMax) - int(c.UsageMin) + 1
			} else {
				field.Usage = c.UsageMin
				field.Count = 1
			}
			offsets[c.ReportID] += field.Count
			fields = append(fields, field)
		}
	}
	return fields, nil
}

func openHandle(path string, access, flags uint32) (windows.Handle, error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(
		pathPtr, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, flags, 0)
}

type deviceOS struct {
	owner *Device
	path  string

	layout     []Collection
	inputLen   int // report lengths including the ID byte
	outputLen  int
	featureLen int

	handle windows.Handle

	readMu    sync.Mutex
	currentOv *windows.Overlapped
	stopping  bool
	doneCh    chan struct{}
}

func (d *deviceOS) open() error {
	handle, err := openHandle(d.path,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_FLAG_OVERLAPPED)
	if err != nil {
		return fmt.Errorf("hid: open %s: %w", d.path, err)
	}
	d.handle = handle
	if d.inputLen > 0 {
		d.doneCh = make(chan struct{})
		go d.readLoop()
	}
	return nil
}

func (d *deviceOS) close() error {
	d.readMu.Lock()
	d.stopping = true
	ov := d.currentOv
	d.readMu.Unlock()
	if ov != nil {
		windows.CancelIoEx(d.handle, ov)
	}
	if d.doneCh != nil {
		<-d.doneCh
	}
	return windows.CloseHandle(d.handle)
}

func (d *deviceOS) readLoop() {
	defer close(d.doneCh)
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return
	}
	defer windows.CloseHandle(event)

	for {
		d.readMu.Lock()
		if d.stopping {
			d.readMu.Unlock()
			return
		}
		ov := &windows.Overlapped{HEvent: event}
		d.currentOv = ov
		d.readMu.Unlock()

		buf := make([]byte, d.inputLen)
		var read uint32
		err := windows.ReadFile(d.handle, buf, nil, ov)
		if err == windows.ERROR_IO_PENDING {
			windows.WaitForSingleObject(event, windows.INFINITE)
			err = windows.GetOverlappedResult(d.handle, ov, &read, false)
		} else if err == nil {
			err = windows.GetOverlappedResult(d.handle, ov, &read, false)
		}

		d.readMu.Lock()
		d.currentOv = nil
		stopping := d.stopping
		d.readMu.Unlock()

		if err != nil || stopping {
			if err != nil && !stopping {
				// The read stream failed without Close:
				// the device went away.
				d.owner.setConnected(false)
			}
			return
		}
		if read > 0 {
			data := make([]byte, read-1)
			copy(data, buf[1:read])
			d.owner.deliverInput(buf[0], data)
		}
	}
}

func (d *deviceOS) sendReport(reportID uint8, data []byte) error {
	if d.outputLen == 0 {
		return fmt.Errorf("hid: device has no output reports")
	}
	buf := make([]byte, d.outputLen)
	buf[0] = reportID
	copy(buf[1:], data)
	return d.writeOverlapped(buf)
}

func (d *deviceOS) writeOverlapped(buf []byte) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	ov := &windows.Overlapped{HEvent: event}
	var written uint32
	err = windows.WriteFile(d.handle, buf, nil, ov)
	if err == windows.ERROR_IO_PENDING {
		windows.WaitForSingleObject(event, windows.INFINITE)
		err = windows.GetOverlappedResult(d.handle, ov, &written, false)
	}
	if err != nil {
		return fmt.Errorf("hid: write report: %w", err)
	}
	return nil
}

func (d *deviceOS) sendFeatureReport(reportID uint8, data []byte) error {
	if d.featureLen == 0 {
		return fmt.Errorf("hid: device has no feature reports")
	}
	buf := make([]byte, d.featureLen)
	buf[0] = reportID
	copy(buf[1:], data)
	ret, _, err := procHidDSetFeature.Call(
		uintptr(d.handle), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)))
	if ret == 0 {
		return fmt.Errorf("hid: HidD_SetFeature: %w", err)
	}
	return nil
}

func (d *deviceOS) receiveFeatureReport(reportID uint8) ([]byte, error) {
	if d.featureLen == 0 {
		return nil, fmt.Errorf("hid: device has no feature reports")
	}
	buf := make([]byte, d.featureLen)
	buf[0] = reportID
	ret, _, err := procHidDGetFeature.Call(
		uintptr(d.handle), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)))
	if ret == 0 {
		return nil, fmt.Errorf("hid: HidD_GetFeature: %w", err)
	}
	return buf[1:], nil
}

func (d *deviceOS) collections() []Collection { return d.layout }

func (d *deviceOS) forget() error { return nil }
