package location

import "testing"

func TestPatchWLOCUpdatesNestedLocation(t *testing.T) {
	location := encodeField(1, 0, encodeVarint(1))
	location = append(location, encodeField(2, 0, encodeVarint(2))...)
	location = append(location, encodeField(3, 0, encodeVarint(50))...)
	payload := encodeField(2, 2, location)
	body := append(make([]byte, 8), byte(len(payload)>>8), byte(len(payload)))
	body = append(body, payload...)

	patched, count, err := patchWLOC(body, Settings{Latitude: 51.5074, Longitude: -0.1278, Accuracy: 25})
	if err != nil {
		t.Fatalf("patchWLOC returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("patched locations = %d, want 1", count)
	}
	fields, err := parseFields(patched[10:])
	if err != nil {
		t.Fatal(err)
	}
	inner, err := parseFields(fields[0].value)
	if err != nil {
		t.Fatal(err)
	}
	latitude, _, _ := readVarint(inner[0].raw, 1)
	longitude, _, _ := readVarint(inner[1].raw, 1)
	if int64(latitude) != int64(51.5074*1e8) || int64(longitude) != int64(-0.1278*1e8) {
		t.Fatalf("coordinates = %d,%d", int64(latitude), int64(longitude))
	}
}

func TestPatchWLOCDoesNotPatchArbitraryMessage(t *testing.T) {
	body := append(encodeField(1, 0, encodeVarint(1)), encodeField(3, 0, encodeVarint(2))...)
	if _, _, err := patchWLOC(body, Settings{Latitude: 1, Longitude: 2, Accuracy: 25}); err == nil {
		t.Fatal("patchWLOC succeeded for a message without location fields")
	}
}
