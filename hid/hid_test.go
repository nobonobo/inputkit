package hid

import "testing"

func TestFilterMatches(t *testing.T) {
	f := Filter{VendorID: 0x2e8a, ProductID: 0x000a}
	if !f.matches(0x2e8a, 0x000a, 0x0001, 0x0004) {
		t.Error("exact filter should match")
	}
	if f.matches(0x2e8a, 0x000b, 0x0001, 0x0004) {
		t.Error("filter matched a different product")
	}
	if !(Filter{}).matches(0x1234, 0x5678, 1, 2) {
		t.Error("empty filter should match everything")
	}
	if !matchesFilters(nil, 0x1234, 0x5678, 1, 2) {
		t.Error("no filters should match everything")
	}
	filters := []Filter{{VendorID: 0x1111}, {VendorID: 0x2222, Usage: 4}}
	if !matchesFilters(filters, 0x2222, 0x9999, 1, 4) {
		t.Error("second filter should match")
	}
	if matchesFilters(filters, 0x2222, 0x9999, 1, 5) {
		t.Error("usage mismatch should not match")
	}
}

func TestIdentityFor(t *testing.T) {
	if got := identityFor(0x2e8a, 0x000a, "SN123", "inst"); got != "2e8a:000a/SN123" {
		t.Errorf("serial identity: got %q", got)
	}
	if got := identityFor(0x2e8a, 0x000a, "", "inst"); got != "2e8a:000a/inst" {
		t.Errorf("instance identity: got %q", got)
	}
	if got := identityFor(0x2e8a, 0x000a, "", ""); got != "2e8a:000a" {
		t.Errorf("bare identity: got %q", got)
	}
}

func TestRegistry(t *testing.T) {
	const id = "2e8a:000a/test-registry"
	unregisterIdentity(id)
	if isRegistered(id) {
		t.Fatal("identity registered before RegisterIdentity")
	}
	RegisterIdentity(id)
	if !isRegistered(id) {
		t.Fatal("identity not registered after RegisterIdentity")
	}
	found := false
	for _, got := range RegisteredIdentities() {
		if got == id {
			found = true
		}
	}
	if !found {
		t.Fatal("identity missing from RegisteredIdentities")
	}
	unregisterIdentity(id)
	if isRegistered(id) {
		t.Fatal("identity still registered after unregister")
	}
}

func TestCollectionByteLength(t *testing.T) {
	c := Collection{
		Inputs: []Field{
			{BitOffset: 0, BitSize: 16, Count: 2}, // 32 bits
			{BitOffset: 32, BitSize: 1, Count: 8}, // 40 bits total
		},
		Children: []Collection{
			{Inputs: []Field{{BitOffset: 0, BitSize: 8, Count: 8}}}, // 64 bits
		},
	}
	if got := c.ByteLength(Input); got != 8 {
		t.Errorf("ByteLength(Input): got %d, want 8", got)
	}
	if got := c.ByteLength(Output); got != 0 {
		t.Errorf("ByteLength(Output): got %d, want 0", got)
	}
}

func TestDeviceRegister(t *testing.T) {
	d := &Device{identity: "2e8a:000a/test-device-register"}
	unregisterIdentity(d.identity)
	if isRegistered(d.identity) {
		t.Fatal("identity registered before Register")
	}
	d.Register()
	if !isRegistered(d.identity) {
		t.Fatal("identity not registered after Device.Register")
	}
	unregisterIdentity(d.identity)
}

func TestDeviceActiveChangeDetection(t *testing.T) {
	d := &Device{decTried: true, dec: NewDecoder(testCollections())}
	report := func(x int16) []byte {
		data := make([]byte, 8)
		putBits(data, 0, 16, uint32(uint16(x)))
		return data
	}
	// The first report only establishes the baseline.
	d.deliverInput(1, report(0))
	if d.Active() {
		t.Fatal("active after the baseline report")
	}
	// Identical reports are not operation.
	d.deliverInput(1, report(0))
	if d.Active() {
		t.Fatal("active after an identical report")
	}
	// A slow ramp in small per-report steps (600 counts
	// is under 2% of the axis): no single step crosses
	// the 3% threshold, the cumulative move does.
	d.deliverInput(1, report(600))
	if d.Active() {
		t.Fatal("active before the ramp crosses the threshold")
	}
	d.deliverInput(1, report(1200))
	if !d.Active() {
		t.Fatal("inactive after the ramp crosses the threshold")
	}
}
