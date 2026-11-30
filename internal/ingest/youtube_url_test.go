package ingest

import (
	"testing"

	"github.com/opini-riset/opini/internal/collect"
)

// Regresi review r1: sanitasi query (R3) sempat membuang ?v= sehingga source_url YouTube menjadi
// "https://www.youtube.com/watch" dan tombol Tonton rusak.
func TestYouTubeURLTetapMemuatIDVideo(t *testing.T) {
	got := stripHandle(collect.YouTube, "https://www.youtube.com/watch?v=Gm8OTGW3-QU&si=abc&feature=share", "kanal")
	if got != "https://www.youtube.com/watch?v=Gm8OTGW3-QU" {
		t.Fatalf("stripHandle youtube = %q", got)
	}
	it := collect.RawItem{Platform: collect.YouTube, NativeID: "Gm8OTGW3-QU", URL: "https://www.youtube.com/watch?v=Gm8OTGW3-QU"}
	if p := PublicURL(it); p != "https://www.youtube.com/watch?v=Gm8OTGW3-QU" {
		t.Fatalf("PublicURL youtube = %q", p)
	}
}
