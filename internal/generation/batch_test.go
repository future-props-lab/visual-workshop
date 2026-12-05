package generation

import "testing"

func TestBatchOutputPolicyMustMatchFrozenImageTaskCount(t *testing.T) {
	for _, count := range []int{1, 4, 9} {
		r, s, m := planFixture(t, "image", false)
		p, err := Build("project", m, r, s, count)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []*Batch{nil, {4, "nodes"}, {9, "composite"}, {4, "unexpected"}, {1, "nodes"}} {
			valid := b == nil && count == 1 || b != nil && b.GridSize == count && (count == 4 || count == 9) && (b.GridOutput == "nodes" || b.GridOutput == "composite")
			if (b.Validate(p) == nil) != valid {
				t.Fatal("batch metadata disagrees with frozen child set", count, b)
			}
		}
	}
}
