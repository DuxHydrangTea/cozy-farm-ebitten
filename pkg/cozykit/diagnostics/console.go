package diagnostics

import "log/slog"

// Panel được chọn bằng phím riêng, không đọc ký tự đăng nhập hay chat.
type Panel uint8

const (
	Overview Panel = iota
	Console
	Performance
	Player
	World
	Network
	Timeline
	Reports
	panelCount
)

var panels = [...]string{"overview", "console", "performance", "player", "world", "network", "timeline", "reports"}

func (p Panel) String() string {
	if p >= panelCount {
		return "unknown"
	}
	return panels[p]
}

var commands = [...]string{"help", "player.inspect", "world.inspect", "network.stats", "performance", "timeline", "log.debug", "log.info", "log.clear", "report.export"}

type Menu struct {
	Visible  bool
	Page     Panel
	Selected int
	Export   bool
}

func (m *Menu) Command() string { return commands[m.Selected] }

func (m *Menu) Next() { m.Page = (m.Page + 1) % panelCount }

func (m *Menu) Select() { m.Selected = (m.Selected + 1) % len(commands) }

// Run chấp nhận danh sách đóng. Không thực thi shell hoặc thay đổi game.
func (m *Menu) Run(cmd string, l *Log) bool {
	switch cmd {
	case "help":
		m.Page = Overview
	case "player.inspect":
		m.Page = Player
	case "world.inspect":
		m.Page = World
	case "network.stats":
		m.Page = Network
	case "performance":
		m.Page = Performance
	case "timeline":
		m.Page = Timeline
	case "log.debug":
		l.SetLevel(slog.LevelDebug)
	case "log.info":
		l.SetLevel(slog.LevelInfo)
	case "log.clear":
		l.Clear()
	case "report.export":
		m.Export = true
	default:
		return false
	}
	return true
}
