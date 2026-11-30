package cutlist

import "testing"

func TestBoardsInSection(t *testing.T) {
	twoByFour := Size{Thickness: mustLength(t, "1.5"), Width: mustLength(t, "3.5")}
	tests := []struct {
		name   string
		part   Size
		splitT bool
		splitW bool
		want   int
	}{
		{
			name:   "two boards through the thickness",
			part:   Size{Thickness: mustLength(t, "3"), Width: mustLength(t, "3.5")},
			splitT: true,
			want:   2,
		},
		{
			name: "thickness split is not allowed",
			part: Size{Thickness: mustLength(t, "3"), Width: mustLength(t, "3.5")},
			want: 0,
		},
		{
			name:   "two boards across the width",
			part:   Size{Thickness: mustLength(t, "1.5"), Width: mustLength(t, "7")},
			splitW: true,
			want:   2,
		},
		{
			name:   "turned so the board width is the thickness",
			part:   Size{Thickness: mustLength(t, "3.5"), Width: mustLength(t, "3")},
			splitW: true,
			want:   2,
		},
		{
			name: "one board",
			part: twoByFour,
			want: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BoardsInSection(tt.part, twoByFour, tt.splitT, tt.splitW); got != tt.want {
				t.Fatalf("boards = %d, want %d", got, tt.want)
			}
		})
	}
}
