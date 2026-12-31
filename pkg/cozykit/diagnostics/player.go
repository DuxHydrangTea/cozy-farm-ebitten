package diagnostics

type PlayerInfo struct {
	Scene           string  `json:"scene"`
	Action          string  `json:"action"`
	Previous        string  `json:"previous"`
	Entered         int     `json:"entered_tick"`
	Direction       string  `json:"intent"`
	Focused         bool    `json:"focused"`
	NeutralRequired bool    `json:"neutral_required"`
	PoseValid       bool    `json:"pose_valid"`
	X               float64 `json:"x"`
	Y               float64 `json:"y"`
	Facing          string  `json:"facing"`
}
