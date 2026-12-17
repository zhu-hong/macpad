package main

import "testing"

func TestClampPointLeavesPointsInsideTheDisplayAlone(t *testing.T) {
	displays := []displayRect{{MinX: 0, MinY: 0, MaxX: 2560, MaxY: 1440}}
	x, y := clampPointToDisplays(1280, 700, displays)
	if x != 1280 || y != 700 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (1280, 700)", x, y)
	}
}

func TestClampPointPullsOvershootBackToTheBottomEdge(t *testing.T) {
	displays := []displayRect{{MinX: 0, MinY: 0, MaxX: 2560, MaxY: 1440}}
	x, y := clampPointToDisplays(1280, 1900, displays)
	if x != 1280 || y != 1439 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (1280, 1439)", x, y)
	}
}

func TestClampPointHandlesTopAndLeftOvershoot(t *testing.T) {
	displays := []displayRect{{MinX: 0, MinY: 0, MaxX: 2560, MaxY: 1440}}
	x, y := clampPointToDisplays(-50, -9, displays)
	if x != 0 || y != 0 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (0, 0)", x, y)
	}
}

func TestClampPointCanCrossIntoAnAdjacentDisplay(t *testing.T) {
	displays := []displayRect{
		{MinX: 0, MinY: 0, MaxX: 2560, MaxY: 1440},
		{MinX: 2560, MinY: 0, MaxX: 5120, MaxY: 1440},
	}
	for _, point := range [][2]float64{{2565, 500}, {2570, 1400}, {3000, 700}} {
		x, y := clampPointToDisplays(point[0], point[1], displays)
		if x != point[0] || y != point[1] {
			t.Fatalf("clampPointToDisplays(%v) = (%v, %v), want unchanged", point, x, y)
		}
	}
	x, y := clampPointToDisplays(9000, 500, displays)
	if x != 5119 || y != 500 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (5119, 500)", x, y)
	}
}

func TestClampPointChoosesTheNearestDisplayAcrossAGap(t *testing.T) {
	displays := []displayRect{
		{MinX: 0, MinY: 0, MaxX: 1000, MaxY: 1000},
		{MinX: 1100, MinY: 0, MaxX: 2000, MaxY: 1000},
	}
	x, y := clampPointToDisplays(1040, 500, displays)
	if x != 999 || y != 500 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (999, 500)", x, y)
	}
	x, y = clampPointToDisplays(1080, 500, displays)
	if x != 1100 || y != 500 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (1100, 500)", x, y)
	}
}

func TestClampPointSupportsNegativeDisplayOrigins(t *testing.T) {
	displays := []displayRect{
		{MinX: -1920, MinY: 0, MaxX: 0, MaxY: 1080},
		{MinX: 0, MinY: 0, MaxX: 2560, MaxY: 1440},
	}
	x, y := clampPointToDisplays(-2000, 500, displays)
	if x != -1920 || y != 500 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want (-1920, 500)", x, y)
	}
}

func TestClampPointWithoutDisplaysIsANoOp(t *testing.T) {
	x, y := clampPointToDisplays(12.5, 33.25, nil)
	if x != 12.5 || y != 33.25 {
		t.Fatalf("clampPointToDisplays() = (%v, %v), want unchanged", x, y)
	}
}
