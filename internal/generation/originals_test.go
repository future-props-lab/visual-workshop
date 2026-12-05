package generation

import (
	"bytes"
	"strings"
	"testing"
)

func TestOriginalFactsAreBoundBeforeBusinessAdmissionAndCannotBeReplaced(t *testing.T) {
	r, s, m := planFixture(t, "image", true)
	p, err := Build("project", m, r, s, 4)
	if err != nil {
		t.Fatal(err)
	}
	if p.OriginalsReady() {
		t.Fatal("unfrozen references ready for admission")
	}
	originals := []Original{{"asset-b", 2, 5, "b.png", "image/png", strings.Repeat("b", 64)}, {"asset-a", 1, 6, "a.png", "image/png", strings.Repeat("a", 64)}}
	bound, err := p.BindOriginals(originals)
	if err != nil || !bound.OriginalsReady() || bound.Digest() == p.Digest() {
		t.Fatal("original facts not bound", err)
	}
	raw, _ := bound.PrivateJSON()
	restored, err := RestorePlan(raw, bound.Digest())
	if err != nil || !restored.OriginalsReady() {
		t.Fatal(err)
	}
	facts, _ := restored.Originals()
	if facts[0].ID != "asset-a" {
		t.Fatal("noncanonical originals")
	}
	facts[0].Revision++
	if _, err := bound.BindOriginals(facts); err == nil {
		t.Fatal("same plan adopted newer revision")
	}
	again, _ := bound.PrivateJSON()
	if !bytes.Equal(raw, again) {
		t.Fatal("caller mutated bound facts")
	}
	for _, bad := range [][]Original{originals[:1], {originals[0], originals[0]}, {{"asset-a", 0, 1, "a", "image/png", "bad"}, originals[0]}} {
		if _, err := p.BindOriginals(bad); err == nil {
			t.Fatal("incomplete/corrupt originals accepted")
		}
	}
}
