package snapshot

import (
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	for _, raw := range []string{"", "a", "a,b\ne,l,x", "a,b\ne,", "a,b\n\n", "a,b\ne,bad id", "a,b\n" + strings.Repeat("e,l\n", 1<<18)} {
		if _, err := Read(strings.NewReader(raw)); err == nil {
			t.Fatalf("accepted invalid %d byte input", len(raw))
		}
	}
	f, err := Read(strings.NewReader("a,b\r\ne,l\r\n"))
	if err != nil || f.ID().Total != 1 {
		t.Fatal(err)
	}
	for _, bounds := range [][2]int{{-1, 1}, {0, 2}, {1, 0}} {
		if _, err = f.Page(t.Context(), bounds[0], bounds[1]); err == nil {
			t.Fatal(bounds)
		}
	}
	page, err := f.Page(t.Context(), 0, 1)
	if err != nil || page[0].TenantID != "a" || page[0].EventID != "e" || page[0].LeadID != "l" {
		t.Fatal(page, err)
	}
	page[0].LeadID = "changed"
	again, err := f.Page(t.Context(), 0, 1)
	if err != nil || again[0].LeadID != "l" {
		t.Fatal(again, err)
	}
}
