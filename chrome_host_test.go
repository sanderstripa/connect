package main

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"
)

func TestNativeFraming(t *testing.T) {
	var buf bytes.Buffer
	want := chromeRequest{ID: 42, Action: "status"}
	if e := writeNativeMessage(&buf, want); e != nil {
		t.Fatal(e)
	}
	var got chromeRequest
	if e := readNativeMessage(&buf, &got); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, e)
	}
}
func TestNativeRejectsLargeMessage(t *testing.T) {
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint32(1024*1024+1))
	if readNativeMessage(&buf, &chromeRequest{}) == nil {
		t.Fatal("accepted oversized message")
	}
}

func TestLoadedExtensionVersionValidation(t *testing.T) {
	for _, v := range []string{"1.5.2", "0.0.1", "65535.0.0"} {
		if !validExtensionVersion(v) {
			t.Fatalf("valid version rejected: %s", v)
		}
	}
	for _, v := range []string{"", "1.5", "v1.5.2", "1.05.2", "65536.0.0", "1.-5.2", "1.5.2.3", "1.5.2\n"} {
		if validExtensionVersion(v) {
			t.Fatalf("invalid version accepted: %s", v)
		}
	}
}
