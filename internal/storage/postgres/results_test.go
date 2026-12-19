package postgres

import "testing"

func TestValuesClause(t *testing.T) {
	for _, tt := range []struct {
		rows, cols int
		want       string
	}{
		{1, 1, "($1)"},
		{1, 3, "($1,$2,$3)"},
		{3, 2, "($1,$2),($3,$4),($5,$6)"},
		{2, 11, "($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11),($12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)"},
	} {
		if got := valuesClause(tt.rows, tt.cols); got != tt.want {
			t.Errorf("valuesClause(%d,%d) = %q, want %q", tt.rows, tt.cols, got, tt.want)
		}
	}
}
