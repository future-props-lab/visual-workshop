package project

import (
	"encoding/json"
	"math"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

type nodePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type nodeBox struct {
	nodePoint
	width, height float64
}

var placementSizes = map[string][2]float64{"text": {300, 180}, "image": {320, 214}, "video": {320, 214}, "audio": {300, 132}}

const placementGap = 32
const placementLimit = 1_000_000

// automaticNodePosition follows the maintained Source obstacle-edge search.
// Stable distance ordering preserves ties; explicit API positions are untouched.
func automaticNodePosition(nodes []entityedit.Item, kind string, anchor nodePoint) (nodePoint, error) {
	size, ok := placementSizes[kind]
	bad := func() (nodePoint, error) {
		return nodePoint{}, canvasError("invalid_node_position", "附近没有可用位置，请移动节点后重试")
	}
	finite := func(p nodePoint) bool {
		return !math.IsNaN(p.X) && !math.IsInf(p.X, 0) && !math.IsNaN(p.Y) && !math.IsInf(p.Y, 0)
	}
	if !ok || !finite(anchor) {
		return bad()
	}
	obstacles := make([]nodeBox, 0, len(nodes))
	for _, node := range nodes {
		dim, ok := placementSizes[nodeString(node, "kind")]
		var p nodePoint
		if !ok || json.Unmarshal(node["position"], &p) != nil || !finite(p) {
			return bad()
		}
		obstacles = append(obstacles, nodeBox{p, dim[0], dim[1]})
	}
	clamp := func(p nodePoint) nodePoint {
		return nodePoint{math.Max(-placementLimit, math.Min(placementLimit-size[0], p.X)), math.Max(-placementLimit, math.Min(placementLimit-size[1], p.Y))}
	}
	start := clamp(anchor)
	free := func(p nodePoint) bool {
		for _, o := range obstacles {
			if p.X < o.X+o.width+placementGap && p.X+size[0]+placementGap > o.X && p.Y < o.Y+o.height+placementGap && p.Y+size[1]+placementGap > o.Y {
				return false
			}
		}
		return true
	}
	if free(start) {
		return start, nil
	}
	candidates := []nodePoint{}
	for _, o := range obstacles {
		left, right := o.X-size[0]-placementGap, o.X+o.width+placementGap
		top, bottom := o.Y-size[1]-placementGap, o.Y+o.height+placementGap
		candidates = append(candidates, nodePoint{right, start.Y}, nodePoint{start.X, bottom}, nodePoint{left, start.Y}, nodePoint{start.X, top}, nodePoint{right, bottom}, nodePoint{left, bottom}, nodePoint{right, top}, nodePoint{left, top})
	}
	distance := func(p nodePoint) float64 { return (p.X-start.X)*(p.X-start.X) + (p.Y-start.Y)*(p.Y-start.Y) }
	sort.SliceStable(candidates, func(i, j int) bool { return distance(candidates[i]) < distance(candidates[j]) })
	radius := math.Max(math.Max(size[0], size[1]), 320) * 2
	for _, p := range candidates {
		if distance(p) <= radius*radius && p == clamp(p) && free(p) {
			return p, nil
		}
	}
	maxX, maxY, minX, minY := math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)
	for _, o := range obstacles {
		maxX = math.Max(maxX, o.X+o.width)
		maxY = math.Max(maxY, o.Y+o.height)
		minX = math.Min(minX, o.X)
		minY = math.Min(minY, o.Y)
	}
	fallbacks := append([]nodePoint{{maxX + placementGap, start.Y}, {start.X, maxY + placementGap}, {minX - size[0] - placementGap, start.Y}, {start.X, minY - size[1] - placementGap}}, candidates...)
	for _, p := range fallbacks {
		bounded := clamp(p)
		if free(bounded) {
			return bounded, nil
		}
	}
	return bad()
}
