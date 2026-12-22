package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

func farmPenCollectLabel(p r.PenCollectPlan) string {
	switch {
	case p.Taken() == 0:
		return "Thu sản phẩm"
	case p.Left() > 0:
		return fmt.Sprintf("Thu %d / %d", p.Taken(), p.Stored())
	default:
		return fmt.Sprintf("Thu %d sản phẩm", p.Taken())
	}
}

func farmPenCollectHint(p r.PenCollectPlan) string {
	switch {
	case p.Stored() == 0:
		return "Chưa có sản phẩm để thu."
	case p.Taken() == 0:
		return fmt.Sprintf("Túi hết chỗ phù hợp; %d vẫn ở chuồng.", p.Stored())
	case p.Left() > 0:
		return fmt.Sprintf("Vừa túi %d; %d sẽ còn ở chuồng.", p.Taken(), p.Left())
	default:
		return fmt.Sprintf("Túi còn chỗ cho cả %d sản phẩm.", p.Stored())
	}
}
