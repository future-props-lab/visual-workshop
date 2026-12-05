package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestRestoreKnownNativePlanRetainsExactBytesAndIndependentCopies(t *testing.T) {
	for _, count := range []int{1, 4, 9} {
		request, snapshot, model := planFixture(t, "image", true)
		p, err := Build("project", model, request, snapshot, count)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := p.PrivateJSON()
		original := bytes.Clone(raw)
		restored, err := RestorePlan(raw, p.Digest())
		if err != nil {
			t.Fatal(count, err)
		}
		raw[0] = '!'
		got, err := restored.PrivateJSON()
		if err != nil || !bytes.Equal(got, original) || !restored.MatchesSnapshot(snapshot) {
			t.Fatal("restoration changed frozen facts", err)
		}
		tasks, _ := restored.Tasks()
		if !bytes.Contains(tasks[len(tasks)-1].Request.Arguments, []byte("900719925474")) {
			t.Fatal("seed precision lost")
		}
		if _, err := json.Marshal(restored); err == nil {
			t.Fatal("restored record exposed as public DTO")
		}
	}
}

func TestRestoreRejectsCorruptUnknownAndNoncanonicalNativePlans(t *testing.T) {
	request, snapshot, model := planFixture(t, "image", true)
	p, err := Build("project", model, request, snapshot, 4)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := p.PrivateJSON()
	if _, err := RestorePlan(raw, "wrong"); err == nil {
		t.Fatal("wrong durable binding accepted")
	}
	for _, change := range []func(*planDocument){
		func(d *planDocument) { d.Format = "source-plan" },
		func(d *planDocument) { d.Owner = "" },
		func(d *planDocument) { d.Tasks[1].ID = d.Tasks[0].ID },
		func(d *planDocument) { d.Tasks = d.Tasks[:2] },
		func(d *planDocument) { d.References = append(d.References, d.References[0]) },
		func(d *planDocument) { d.Tasks[0].ReferenceTitles["asset-a"] = "batch title" },
		func(d *planDocument) { d.Tasks[0].InputRevision = json.RawMessage(`{"id":"not-a-revision"}`) },
	} {
		d, _ := p.document()
		change(&d)
		bad, _ := json.Marshal(d)
		sum := sha256.Sum256(bad)
		if _, err := RestorePlan(bad, hex.EncodeToString(sum[:])); err == nil {
			t.Fatal("malformed durable native record accepted")
		}
	}
	bad := append(bytes.Clone(raw), '\n')
	sum := sha256.Sum256(bad)
	if _, err := RestorePlan(bad, hex.EncodeToString(sum[:])); err == nil {
		t.Fatal("noncanonical bytes accepted")
	}
}
