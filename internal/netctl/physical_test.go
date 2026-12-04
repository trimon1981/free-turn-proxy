package netctl

import "testing"

func TestPhysicalInterfaceIndices(t *testing.T) {
	SetPhysicalInterfaceIndices(12, 34)
	t.Cleanup(func() { SetPhysicalInterfaceIndices(0, 0) })

	v4, v6 := physicalInterfaceIndices()
	if v4 != 12 || v6 != 34 {
		t.Fatalf("indices = (%d, %d), want (12, 34)", v4, v6)
	}

	SetPhysicalInterfaceIndices(56, 0)
	v4, v6 = physicalInterfaceIndices()
	if v4 != 56 || v6 != 0 {
		t.Fatalf("updated indices = (%d, %d), want (56, 0)", v4, v6)
	}
}
