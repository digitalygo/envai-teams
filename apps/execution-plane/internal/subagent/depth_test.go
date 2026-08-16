package subagent

import "testing"

func TestDepthOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		parentChainLength int
		want              int
	}{
		{"fresh orchestrator completion", 0, 0},
		{"direct child", 1, 1},
		{"two parents up to root", 2, 2},
		{"deep chain", 5, 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := DepthOf(tt.parentChainLength); got != tt.want {
				t.Errorf("DepthOf(%d) = %d, want %d", tt.parentChainLength, got, tt.want)
			}
		})
	}
}

func TestCheckDepth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		depth   int
		limit   int
		wantErr bool
		wantMsg string
	}{
		{"depth below limit is fine", 0, 1, false, ""},
		{"depth below larger limit is fine", 1, 2, false, ""},
		{"boundary depth equals limit fails", 1, 1, true, "Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents."},
		{"boundary depth equals limit two fails", 2, 2, true, "Subagent depth limit reached (2). Increase subagent_depth to allow nested subagents."},
		{"depth above limit fails", 3, 2, true, "Subagent depth limit reached (2). Increase subagent_depth to allow nested subagents."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := CheckDepth(tt.depth, tt.limit)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CheckDepth(%d, %d) error = %v, wantErr %v", tt.depth, tt.limit, err, tt.wantErr)
			}
			if err != nil && err.Error() != tt.wantMsg {
				t.Errorf("CheckDepth(%d, %d) message = %q, want %q", tt.depth, tt.limit, err.Error(), tt.wantMsg)
			}
		})
	}
}
