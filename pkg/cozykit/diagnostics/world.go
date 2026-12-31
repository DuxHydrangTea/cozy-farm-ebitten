package diagnostics

type WorldInfo struct {
	Available bool    `json:"available"`
	Revision  int64   `json:"revision"`
	Plots     int     `json:"plots"`
	Objects   int     `json:"objects"`
	Peers     int     `json:"peers"`
	CameraX   int     `json:"camera_x"`
	CameraY   int     `json:"camera_y"`
	Hover     bool    `json:"hover"`
	Row       int     `json:"row"`
	Col       int     `json:"col"`
	Planted   bool    `json:"planted"`
	Crop      int     `json:"crop"`
	Growth    float64 `json:"growth"`
	Moist     float64 `json:"moist"`
	Object    bool    `json:"object"`
	Kind      int     `json:"kind"`
	Solid     bool    `json:"solid"`
	Animals   int     `json:"animals"`
}
