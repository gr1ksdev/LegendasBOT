package services

import (
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
)

func intPtr(v int) *int { return &v }

func TestLayoutPositionsExplicitXYPreservesGaps(t *testing.T) {
	positions, err := layoutPositions([][]types.ButtonLayoutItem{
		{{ID: "a", PositionX: intPtr(2), PositionY: intPtr(0)}},
		{},
		{{ID: "b", PositionX: intPtr(0), PositionY: intPtr(2)}},
	})
	if err != nil {
		t.Fatalf("layoutPositions: %v", err)
	}
	if len(positions) != 2 || positions[0].X != 2 || positions[0].Y != 0 || positions[1].X != 0 || positions[1].Y != 2 {
		t.Fatalf("posições inesperadas: %+v", positions)
	}
}

func TestLayoutPositionsFallsBackToGridIndexes(t *testing.T) {
	positions, err := layoutPositions([][]types.ButtonLayoutItem{
		{{ID: "a"}, {ID: "b"}},
		{{ID: "c"}},
	})
	if err != nil {
		t.Fatalf("layoutPositions: %v", err)
	}
	want := [][2]int{{0, 0}, {1, 0}, {0, 1}}
	for i, w := range want {
		if positions[i].X != w[0] || positions[i].Y != w[1] {
			t.Fatalf("posição %d = (%d,%d), esperado (%d,%d)", i, positions[i].X, positions[i].Y, w[0], w[1])
		}
	}
}

func TestLayoutPositionsRejectsDuplicatesAndInvalid(t *testing.T) {
	cases := [][][]types.ButtonLayoutItem{
		{{{ID: "a", PositionX: intPtr(0), PositionY: intPtr(0)}, {ID: "a", PositionX: intPtr(1), PositionY: intPtr(0)}}},
		{{{ID: "a", PositionX: intPtr(0), PositionY: intPtr(0)}, {ID: "b", PositionX: intPtr(0), PositionY: intPtr(0)}}},
		{{{ID: "a", PositionX: intPtr(-1), PositionY: intPtr(0)}}},
	}
	for i, layout := range cases {
		if _, err := layoutPositions(layout); err == nil {
			t.Fatalf("caso %d: esperava erro", i)
		}
	}
}
