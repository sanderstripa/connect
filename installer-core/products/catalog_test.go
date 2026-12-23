package products

import (
	"bytes"
	"image/png"
	"testing"
)

func TestVPNWindowUsesProductIcon(t *testing.T) {
	c := Configure("connect", "", nil)
	image, err := png.Decode(bytes.NewReader(c.Icon))
	if err != nil {
		t.Fatal(err)
	}
	if image.Bounds().Dx() != 256 || image.Bounds().Dy() != 256 {
		t.Fatal("VPN window icon must be 256px")
	}
	if _, _, _, a := image.At(0, 0).RGBA(); a != 0 {
		t.Fatal("VPN window icon must be transparent outside the circle")
	}
	if len(Configure("screenshot", "", nil).Icon) != 0 {
		t.Fatal("VPN icon leaked to another product")
	}
}

func TestGuidedFlowIsDeclaredByProductConfig(t *testing.T) {
	if !Configure("connect", "", nil).Guided {
		t.Fatal("CONNECT VPN must keep the four-stage installer")
	}
	aruni := Configure("aruni", "", nil)
	if !aruni.Guided || aruni.Chrome || aruni.Name != "Aruni" || aruni.DisplayName != "Aruni Preview" || aruni.WebviewUserData != "Aruni Setup" || !aruni.ShowVersion || aruni.VersionSuffix != "Preview" {
		t.Fatalf("unexpected Aruni product config: %+v", aruni)
	}
	for _, id := range []string{"screenshot", "screencast", "torrent", "soulu"} {
		if Configure(id, "", nil).Guided {
			t.Fatalf("%s unexpectedly enabled the four-stage installer", id)
		}
	}
}
