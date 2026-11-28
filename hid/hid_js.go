//go:build js

package hid

import (
	"errors"
	"fmt"
	"syscall/js"
)

// WebHID backend. The mapping to the API in hid.go is
// nearly one-to-one, because the API is shaped after
// WebHID:
//
//   - Devices is navigator.hid.getDevices(): the browser's
//     granted devices. The grant registry in hid.go is not
//     consulted; the browser is the registry.
//   - RequestDevice is navigator.hid.requestDevice(): it
//     must be called from a user gesture, shows the
//     browser picker, and returns what the user granted.
//     Unpermitted devices are invisible to the page by
//     design, so filters can only narrow by IDs the app
//     already knows.
//   - Input reports arrive as inputreport events; the
//     event's reportId and data (which excludes the ID
//     byte) already match the API's split form.
//
// All WebHID operations are promises; await blocks the
// calling goroutine until one settles.

func hidObject() (js.Value, error) {
	nav := js.Global().Get("navigator")
	if nav.IsUndefined() {
		return js.Undefined(), ErrUnavailable
	}
	hidObj := nav.Get("hid")
	if hidObj.IsUndefined() || hidObj.IsNull() {
		return js.Undefined(), ErrUnavailable
	}
	return hidObj, nil
}

// await blocks until the promise settles and returns its
// value or an error built from the rejection.
func await(promise js.Value) (js.Value, error) {
	type result struct {
		val js.Value
		err error
	}
	ch := make(chan result, 1)
	thenFn := js.FuncOf(func(this js.Value, args []js.Value) any {
		val := js.Undefined()
		if len(args) > 0 {
			val = args[0]
		}
		ch <- result{val, nil}
		return nil
	})
	catchFn := js.FuncOf(func(this js.Value, args []js.Value) any {
		msg := "unknown error"
		if len(args) > 0 {
			if m := args[0].Get("message"); !m.IsUndefined() {
				msg = m.String()
			} else {
				msg = args[0].String()
			}
		}
		ch <- result{js.Undefined(), fmt.Errorf("hid: %s", msg)}
		return nil
	})
	promise.Call("then", thenFn)
	promise.Call("catch", catchFn)
	r := <-ch
	thenFn.Release()
	catchFn.Release()
	return r.val, r.err
}

// Devices returns the devices the browser has granted to
// this origin and that are currently connected.
func Devices() ([]*Device, error) {
	hidObj, err := hidObject()
	if err != nil {
		return nil, err
	}
	list, err := await(hidObj.Call("getDevices"))
	if err != nil {
		return nil, err
	}
	return wrapDevices(list), nil
}

// Candidates lists the granted devices matching any of
// the filters. WebHID cannot enumerate ungranted devices,
// so there are no ungranted candidates to show; use
// RequestDevice to grant new ones.
func Candidates(filters []Filter) ([]*Device, error) {
	all, err := Devices()
	if err != nil {
		return nil, err
	}
	var out []*Device
	for _, d := range all {
		if matchesFilters(filters, d.vendorID, d.productID, d.usagePage, d.usage) {
			out = append(out, d)
		}
	}
	return out, nil
}

// RequestDevice shows the browser's device picker and
// returns the devices the user granted. It must be called
// from a user-gesture handler; the browser rejects the
// promise otherwise.
func RequestDevice(filters []Filter) ([]*Device, error) {
	hidObj, err := hidObject()
	if err != nil {
		return nil, err
	}
	options := map[string]any{}
	if len(filters) > 0 {
		jsFilters := make([]any, 0, len(filters))
		for _, f := range filters {
			jf := map[string]any{}
			if f.VendorID != 0 {
				jf["vendorId"] = int(f.VendorID)
			}
			if f.ProductID != 0 {
				jf["productId"] = int(f.ProductID)
			}
			if f.UsagePage != 0 {
				jf["usagePage"] = int(f.UsagePage)
			}
			if f.Usage != 0 {
				jf["usage"] = int(f.Usage)
			}
			jsFilters = append(jsFilters, jf)
		}
		options["filters"] = jsFilters
	}
	list, err := await(hidObj.Call("requestDevice", options))
	if err != nil {
		return nil, err
	}
	return wrapDevices(list), nil
}

func wrapDevices(list js.Value) []*Device {
	var out []*Device
	for i := 0; i < list.Length(); i++ {
		out = append(out, makeDevice(list.Index(i)))
	}
	assignIdentities(out)
	return out
}

func makeDevice(dev js.Value) *Device {
	os := &deviceOS{dev: dev}
	device := &Device{
		os:        os,
		vendorID:  uint16(dev.Get("vendorId").Int()),
		productID: uint16(dev.Get("productId").Int()),
		product:   dev.Get("productName").String(),
	}
	if sn := dev.Get("serialNumber"); !sn.IsUndefined() && !sn.IsNull() {
		device.serial = sn.String()
	}
	tracker := newOffsetTracker()
	collections := dev.Get("collections")
	for i := 0; i < collections.Length(); i++ {
		os.layout = append(os.layout, buildCollection(collections.Index(i), tracker))
	}
	if len(os.layout) > 0 {
		device.usagePage = os.layout[0].UsagePage
		device.usage = os.layout[0].Usage
	}
	device.connected = true
	os.owner = device
	os.watchPresence()
	return device
}

// offsetTracker accumulates bit offsets per report kind
// and ID across the whole collection tree, since a report
// is the concatenation of every collection's items.
type offsetTracker struct {
	byKind [3]map[uint8]int
}

func newOffsetTracker() *offsetTracker {
	return &offsetTracker{}
}

func (t *offsetTracker) next(kind ReportKind, reportID uint8, bits int) int {
	m := t.byKind[kind]
	if m == nil {
		m = map[uint8]int{}
		t.byKind[kind] = m
	}
	offset := m[reportID]
	m[reportID] += bits
	return offset
}

func buildCollection(node js.Value, tracker *offsetTracker) Collection {
	collection := Collection{
		UsagePage: uint16(node.Get("usagePage").Int()),
		Usage:     uint16(node.Get("usage").Int()),
		Inputs:    buildFields(node.Get("inputs"), Input, tracker),
		Outputs:   buildFields(node.Get("outputs"), Output, tracker),
		Features:  buildFields(node.Get("features"), Feature, tracker),
	}
	children := node.Get("children")
	for i := 0; i < children.Length(); i++ {
		collection.Children = append(collection.Children,
			buildCollection(children.Index(i), tracker))
	}
	return collection
}

func buildFields(reports js.Value, kind ReportKind, tracker *offsetTracker) []Field {
	var fields []Field
	for i := 0; i < reports.Length(); i++ {
		report := reports.Index(i)
		reportID := uint8(report.Get("reportId").Int())
		items := report.Get("items")
		for j := 0; j < items.Length(); j++ {
			item := items.Index(j)
			field := Field{
				ReportID:   reportID,
				BitSize:    item.Get("reportSize").Int(),
				Count:      item.Get("reportCount").Int(),
				LogicalMin: int32(item.Get("logicalMinimum").Int()),
				LogicalMax: int32(item.Get("logicalMaximum").Int()),
				HasNull:    item.Get("hasNull").Bool(),
			}
			// WebHID usages are 32-bit extended values:
			// usage page in the high half, usage ID in
			// the low half.
			usageMin := uint32(item.Get("usageMinimum").Int())
			usageMax := uint32(item.Get("usageMaximum").Int())
			usages := item.Get("usages")
			if item.Get("isRange").Bool() {
				field.IsRange = true
				field.UsagePage = uint16(usageMin >> 16)
				field.UsageMin = uint16(usageMin)
				field.UsageMax = uint16(usageMax)
				field.Usage = field.UsageMin
			} else if usages.Length() > 0 {
				first := uint32(usages.Index(0).Int())
				field.UsagePage = uint16(first >> 16)
				field.Usage = uint16(first)
			} else {
				field.UsagePage = uint16(usageMin >> 16)
				field.Usage = uint16(usageMin)
			}
			field.BitOffset = tracker.next(kind, reportID,
				field.BitSize*field.Count)
			fields = append(fields, field)
		}
	}
	return fields
}

type deviceOS struct {
	owner  *Device
	dev    js.Value
	layout []Collection

	onInput js.Func

	// Presence listeners on navigator.hid, kept for the
	// wrapper's lifetime (never released; wrappers are
	// few and page-scoped).
	onConnect    js.Func
	onDisconnect js.Func
}

// watchPresence keeps Connected in step with the
// browser's connect / disconnect events for this
// device. WebHID revives the same HIDDevice object when
// a granted device comes back, so both transitions land
// on this wrapper.
func (d *deviceOS) watchPresence() {
	hidObj, err := hidObject()
	if err != nil {
		return
	}
	mine := func(args []js.Value) bool {
		if len(args) == 0 {
			return false
		}
		return args[0].Get("device").Equal(d.dev)
	}
	d.onDisconnect = js.FuncOf(func(this js.Value, args []js.Value) any {
		if mine(args) {
			d.owner.setConnected(false)
		}
		return nil
	})
	d.onConnect = js.FuncOf(func(this js.Value, args []js.Value) any {
		if mine(args) {
			d.owner.setConnected(true)
		}
		return nil
	})
	hidObj.Call("addEventListener", "disconnect", d.onDisconnect)
	hidObj.Call("addEventListener", "connect", d.onConnect)
}

func (d *deviceOS) open() error {
	if !d.dev.Get("opened").Bool() {
		if _, err := await(d.dev.Call("open")); err != nil {
			return err
		}
	}
	d.onInput = js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		event := args[0]
		view := event.Get("data")
		data := dataViewBytes(view)
		d.owner.deliverInput(uint8(event.Get("reportId").Int()), data)
		return nil
	})
	d.dev.Call("addEventListener", "inputreport", d.onInput)
	return nil
}

var noopCallback = js.FuncOf(func(this js.Value, args []js.Value) any { return nil })

func (d *deviceOS) close() error {
	if d.onInput.Truthy() {
		d.dev.Call("removeEventListener", "inputreport", d.onInput)
		d.onInput.Release()
		d.onInput = js.Func{}
	}
	if d.dev.Get("opened").Bool() {
		// Fire and forget; swallow a rejection so it does
		// not surface as an unhandled promise rejection.
		d.dev.Call("close").Call("catch", noopCallback)
	}
	return nil
}

func (d *deviceOS) sendReport(reportID uint8, data []byte) error {
	_, err := await(d.dev.Call("sendReport", int(reportID), bytesToJS(data)))
	return err
}

func (d *deviceOS) sendFeatureReport(reportID uint8, data []byte) error {
	_, err := await(d.dev.Call("sendFeatureReport", int(reportID), bytesToJS(data)))
	return err
}

func (d *deviceOS) receiveFeatureReport(reportID uint8) ([]byte, error) {
	view, err := await(d.dev.Call("receiveFeatureReport", int(reportID)))
	if err != nil {
		return nil, err
	}
	return dataViewBytes(view), nil
}

func (d *deviceOS) collections() []Collection { return d.layout }

func (d *deviceOS) forget() error {
	forget := d.dev.Get("forget")
	if forget.IsUndefined() {
		return errors.New("hid: this browser does not support forgetting devices")
	}
	_, err := await(d.dev.Call("forget"))
	return err
}

func bytesToJS(data []byte) js.Value {
	arr := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(arr, data)
	return arr
}

func dataViewBytes(view js.Value) []byte {
	n := view.Get("byteLength").Int()
	out := make([]byte, n)
	if n > 0 {
		u8 := js.Global().Get("Uint8Array").New(
			view.Get("buffer"), view.Get("byteOffset"), n)
		js.CopyBytesToGo(out, u8)
	}
	return out
}
