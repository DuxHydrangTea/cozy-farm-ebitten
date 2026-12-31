//go:build !js

package desktop

import "fmt"

// Message identity stays separate from the localized display text.
// Dynamic quotes and server errors enter through notifyText.
type mmoNoticeID uint16
type mmoNoticeKind uint8

const (
	noticeClear mmoNoticeKind = iota
	noticeHint
	noticeReceipt
	noticeRecovery
	noticeError
	noticeSession
)
const (
	msgDynamic mmoNoticeID = iota
	msgReviewExpired
	msgInvalidRequest
	msgBuildStop
	msgReviewChanged
	msgConfirmStop
	msgBuildHelp
	msgCollectStop
	msgPlacementStop
	msgSelectAfterSync
	msgPickDestination
	msgCannotMove
	msgFarmOffline
	msgCooldown
	msgActionPending
	msgCadenceLost
	msgCheckCommand
	msgInvalidTool
	msgActionBusy
	msgBagFull
	msgCadenceFull
	msgCheckReceipt
	msgCheckCooldown
	msgUnknownCommand
	msgSyncAccepted
	msgSyncFinished
	msgHolding
	msgScheduled
	msgWaiting
	msgDisconnected
	msgWaitingForFarm
	msgCadenceSync
	msgActionAccepted
	msgSeedPlanted
	msgWaterCount
	msgHoeCount
	msgHarvestCount
	msgItemReceived
	msgImpactConfirmed
	msgStateChecked
	msgVerifyCommand
	msgNoSeeds
	msgStopBeforeTool
	msgRequestFailed
	msgNoCadence
	msgWrongMode
	msgAwaitMode
	msgAwaitRevision
	msgAwaitPosition
	msgAwaitStopped
	msgAwaitCounter
	msgWrongRequest
	msgBadSession
	msgToolSession
	msgRefillLogin
	msgReceiptLogin
	msgRetryLogin
	msgReadLogin
	msgRetryOriginal
	msgRefillMismatch
	msgVerifyReceipt
	msgSyncFailed
	msgVenueChanged
	msgForbidden
	msgWatered
	msgRefilled
	msgGreeted
	msgGifted
	msgDonated
	msgSeedReward
	msgCeremony
	msgStoryRead
	msgOrderPinned
	msgOrderUnpinned
	msgCollectionReward
	msgObserved
	msgShipped
	msgWithdrawn
	msgBuildingUpdated
	msgKitchenUpdated
	msgStockUpdated
	msgTraded
	msgHarvested
	msgClear
	msgLogoutUnconfirmed
	msgLoggedOut
	msgAwaitStop
	msgProgressChanged
	msgFishingExpired
	msgFishingChanged
	msgFishingClosed
	msgFishingRead
	msgFishingClosePending
	msgFishingVerify
	msgFishingSynced
	msgFishingNoReward
	msgVerifyResult
	msgFurnitureExpired
	msgFurniturePending
	msgFurnitureSync
	msgFurnitureUpdated
	msgFurnitureRejected
	msgFurnitureVerified
	msgCheckLocation
	msgEnteredHouse
	msgReturnedFarm
	msgIndoorLost
	msgAwaitFarm
	msgAwaitQuantity
	msgInvalidQuantity
	msgQuantityChanged
	msgJournalChanged
	msgSessionExpired
	msgIdentityMismatch
	msgJournalSession
	msgJournalSync
	msgJournalClock
	msgJournalPosition
	msgOwnerMismatch
	msgMapInvalid
	msgMapSession
	msgMapStop
	msgMapChanged
	msgMapPosition
	msgConnectingFarm
	msgWrongFarm
	msgMovementHelp
	msgMovementLost
	msgCredentials
	msgVerifyRefill
	msgVerifyFurniture
	msgStaleSnapshot
	msgMissingArt
	msgLoginCanceled
	msgWarehouseRange
	msgSelectionChanged
	msgInteractionStop
	msgDataChanged
	msgFacilityChanged
	msgRefillStop
	msgCanFull
	msgRefillRange
	msgRefillMoving
	msgRefillChecked
	msgTradeSession
	msgTradeUnavailable
	msgCounterChanged
	msgTownGate
	msgTownLost
	msgVerifyChannel
	msgTownEntered
	msgVerifyReturn
	msgCount
)

type mmoNoticeTemplate struct {
	kind   mmoNoticeKind
	format string
}

var mmoNotices = [msgCount]mmoNoticeTemplate{
	msgReviewExpired:       {noticeError, "Vị trí hoặc nông trại đã đổi. Hãy chọn lại."},
	msgInvalidRequest:      {noticeError, "Không tạo được yêu cầu hợp lệ."},
	msgBuildStop:           {noticeHint, "Dừng lại và chờ đồng bộ trước khi xây."},
	msgReviewChanged:       {noticeError, "Vị trí hoặc nông trại đã đổi. Chọn lại."},
	msgConfirmStop:         {noticeHint, "Chờ server xác nhận đã dừng. Bấm xác nhận lại."},
	msgBuildHelp:           {noticeHint, "Xây & mở rộng · B đóng, chọn mẫu hoặc vị trí."},
	msgCollectStop:         {noticeHint, "Dừng lại trước khi nhận công trình."},
	msgPlacementStop:       {noticeHint, "Dừng lại trước khi chọn vị trí."},
	msgSelectAfterSync:     {noticeHint, "Chờ đồng bộ trước khi chọn vật thể."},
	msgPickDestination:     {noticeHint, "Chọn vị trí mới."},
	msgCannotMove:          {noticeError, "Không thể di chuyển vật thể này."},
	msgFarmOffline:         {noticeError, "Chưa có kết nối nông trại để thao tác."},
	msgCooldown:            {noticeHint, "Công cụ đang hồi."},
	msgActionPending:       {noticeError, "Còn thao tác chưa xác nhận."},
	msgCadenceLost:         {noticeRecovery, "Đã mất kết nối; cần kiểm tra lệnh cũ."},
	msgCheckCommand:        {noticeRecovery, "Mất kết nối. Kiểm tra lại lệnh trên server."},
	msgInvalidTool:         {noticeError, "Không thể sử dụng công cụ tại đây."},
	msgActionBusy:          {noticeError, "Server đang xử lý thao tác khác."},
	msgBagFull:             {noticeError, "Túi đồ đã đầy."},
	msgCadenceFull:         {noticeRecovery, "Phiên thao tác đã đầy. Đang kết nối lại để kiểm tra lệnh cũ."},
	msgCheckReceipt:        {noticeRecovery, "Chưa nhận xác nhận. Chỉ kiểm tra lệnh cũ."},
	msgCheckCooldown:       {noticeRecovery, "Công cụ đang hồi. Kiểm tra lại lệnh cũ."},
	msgUnknownCommand:      {noticeRecovery, "Chưa xác minh được lệnh. Kiểm tra lại."},
	msgSyncAccepted:        {noticeRecovery, "Server đã xử lý. Đang đồng bộ nông trại."},
	msgSyncFinished:        {noticeRecovery, "Lệnh đã kết thúc. Đang đồng bộ nông trại."},
	msgHolding:             {noticeHint, "Đang giữ công cụ. Thả để thao tác."},
	msgScheduled:           {noticeHint, "Đã lên lịch thao tác; chờ kết quả server."},
	msgWaiting:             {noticeRecovery, "Đang chờ server."},
	msgDisconnected:        {noticeRecovery, "Mất kết nối. Cần kiểm tra lệnh cũ."},
	msgWaitingForFarm:      {noticeRecovery, "Chờ kết nối farm; chưa thể kiểm tra lệnh."},
	msgCadenceSync:         {noticeRecovery, "Server đã kết thúc lệnh. Đang đồng bộ…"},
	msgActionAccepted:      {noticeReceipt, "Server đã xử lý thao tác."},
	msgSeedPlanted:         {noticeReceipt, "Server đã gieo hạt."},
	msgWaterCount:          {noticeReceipt, "Server đã tưới %d ô."},
	msgHoeCount:            {noticeReceipt, "Server đã cuốc %d ô."},
	msgHarvestCount:        {noticeReceipt, "Server đã thu +%d nông sản vào túi."},
	msgItemReceived:        {noticeReceipt, "Server đã nhận +%d %s."},
	msgImpactConfirmed:     {noticeReceipt, "Server đã xác nhận tác động."},
	msgStateChecked:        {noticeHint, "Đã kiểm tra trạng thái server. Chọn thao tác mới."},
	msgVerifyCommand:       {noticeRecovery, "Còn lệnh chưa xác nhận. Đang tự xác minh đúng lệnh cũ."},
	msgNoSeeds:             {noticeError, "Không có hạt giống. Chọn hạt từ túi trước."},
	msgStopBeforeTool:      {noticeHint, "Dừng lại và chờ đồng bộ vị trí trước khi thao tác."},
	msgRequestFailed:       {noticeError, "Không tạo được yêu cầu."},
	msgNoCadence:           {noticeError, "Chưa có transport cadence; công cụ đang khóa."},
	msgWrongMode:           {noticeError, "Lệnh cũ thuộc chế độ khác."},
	msgAwaitMode:           {noticeError, "Server chưa xác nhận lệnh theo phiên di chuyển. Chờ tự xác minh quyền thao tác."},
	msgAwaitRevision:       {noticeHint, "Chờ đồng bộ tiến trình trước khi thao tác."},
	msgAwaitPosition:       {noticeHint, "Dừng lại và chờ vị trí server."},
	msgAwaitStopped:        {noticeHint, "Chờ server xác nhận đã dừng và đúng tiến trình."},
	msgAwaitCounter:        {noticeHint, "Dừng lại ở đúng quầy và chờ phố cập nhật."},
	msgWrongRequest:        {noticeError, "Lệnh trước đó không khớp."},
	msgBadSession:          {noticeError, "Lệnh hoặc phiên không hợp lệ."},
	msgToolSession:         {noticeError, "Công cụ cần phiên thao tác M2."},
	msgRefillLogin:         {noticeRecovery, "Kết quả châm bình chưa khớp. Đăng nhập lại để đồng bộ."},
	msgReceiptLogin:        {noticeRecovery, "Server đã xử lý. Đăng nhập lại để đồng bộ tiến trình."},
	msgRetryLogin:          {noticeRecovery, "Phiên đã hết. Đăng nhập lại để tiếp tục lệnh chưa xác nhận."},
	msgReadLogin:           {noticeRecovery, "Phiên đã hết. Đăng nhập lại để đọc tiến trình server."},
	msgRetryOriginal:       {noticeRecovery, "Chưa nhận xác nhận. Đang tự xác minh đúng lệnh cũ."},
	msgRefillMismatch:      {noticeRecovery, "Kết quả châm bình không khớp. Đang tự xác minh lại."},
	msgVerifyReceipt:       {noticeRecovery, "Server đã xử lý. Đang tự xác minh kết quả."},
	msgSyncFailed:          {noticeError, "Không đồng bộ được dữ liệu mới. Hãy thử lại."},
	msgVenueChanged:        {noticeError, "Phiên/quầy đã đổi. Chọn lại lệnh sau khi đồng bộ."},
	msgForbidden:           {noticeError, "Không có quyền thao tác. Hãy đăng nhập lại."},
	msgWatered:             {noticeReceipt, "Server đã tưới cây."},
	msgRefilled:            {noticeReceipt, "Server đã châm đầy bình."},
	msgGreeted:             {noticeReceipt, "Server đã ghi nhận chào hỏi."},
	msgGifted:              {noticeReceipt, "Server đã ghi nhận tặng quà."},
	msgDonated:             {noticeReceipt, "Server đã ghi nhận đóng góp."},
	msgSeedReward:          {noticeReceipt, "Server đã trao hạt giống."},
	msgCeremony:            {noticeReceipt, "Server đã ghi nhận dự lễ."},
	msgStoryRead:           {noticeReceipt, "Server đã đánh dấu mẩu chuyện đã đọc."},
	msgOrderPinned:         {noticeReceipt, "Server đã ghim đơn hàng."},
	msgOrderUnpinned:       {noticeReceipt, "Server đã bỏ ghim đơn hàng."},
	msgCollectionReward:    {noticeReceipt, "Server đã nhận phần thưởng bộ sưu tập."},
	msgObserved:            {noticeReceipt, "Server đã ghi nhận quan sát."},
	msgShipped:             {noticeReceipt, "Server đã gửi %d vào giỏ giao hàng."},
	msgWithdrawn:           {noticeReceipt, "Server đã lấy %d về túi."},
	msgBuildingUpdated:     {noticeReceipt, "Server đã cập nhật công trình."},
	msgKitchenUpdated:      {noticeReceipt, "Server đã xác nhận đơn/mẻ bếp."},
	msgStockUpdated:        {noticeReceipt, "Server đã cập nhật kho giống/công cụ."},
	msgTraded:              {noticeReceipt, "Server đã %s %d × %s."},
	msgHarvested:           {noticeReceipt, "Server đã thu hoạch vào túi."},
	msgClear:               {noticeClear, ""},
	msgLogoutUnconfirmed:   {noticeSession, "Đã đăng xuất trên máy; server chưa xác nhận hủy phiên."},
	msgLoggedOut:           {noticeSession, "Đã đăng xuất."},
	msgAwaitStop:           {noticeHint, "Chờ server xác nhận đã dừng."},
	msgProgressChanged:     {noticeError, "Tiến trình đã đổi. Chọn lại."},
	msgFishingExpired:      {noticeRecovery, "Phiên đã hết, đăng nhập lại để đồng bộ câu cá."},
	msgFishingChanged:      {noticeRecovery, "Kết nối đã thay đổi. Đăng nhập lại để đồng bộ câu cá."},
	msgFishingClosed:       {noticeReceipt, "Đã thu dây câu và đồng bộ nông trại."},
	msgFishingRead:         {noticeRecovery, "Đã đọc tiến trình; chưa xác nhận đóng lượt câu."},
	msgFishingClosePending: {noticeRecovery, "Chưa xác nhận đóng lượt câu; tiến trình chưa xác minh. Đang tự xác minh."},
	msgFishingVerify:       {noticeRecovery, "Chưa xác minh được tiến trình sau lượt câu. Đang tự xác minh."},
	msgFishingSynced:       {noticeReceipt, "Đã đồng bộ nông trại sau khi thu dây câu."},
	msgFishingNoReward:     {noticeRecovery, "Đã đọc tiến trình; chưa xác nhận đóng lượt câu. Không có phần thưởng tự động."},
	msgVerifyResult:        {noticeRecovery, "Chưa xác minh kết quả. Đang tự xác minh trước khi tiếp tục."},
	msgFurnitureExpired:    {noticeRecovery, "Phiên đã hết. Đăng nhập lại để xác minh giao dịch."},
	msgFurniturePending:    {noticeRecovery, "Chưa có xác nhận. Đang tự xác minh đúng giao dịch."},
	msgFurnitureSync:       {noticeRecovery, "Đang tự xác minh tiến trình nội thất."},
	msgFurnitureUpdated:    {noticeReceipt, "Server đã cập nhật nội thất."},
	msgFurnitureRejected:   {noticeError, "Giao dịch chưa thực hiện. Hãy xem lại."},
	msgFurnitureVerified:   {noticeReceipt, "Đã xác minh giao dịch. Đang tự kiểm tra chế độ nhà/sân."},
	msgCheckLocation:       {noticeRecovery, "Chưa xác minh được chế độ. Đang tự kiểm tra lại; Esc: menu."},
	msgEnteredHouse:        {noticeHint, "Đã vào nhà. WASD để đi, E ở cửa để ra."},
	msgReturnedFarm:        {noticeHint, "Đã xác minh đang ở sân nông trại."},
	msgIndoorLost:          {noticeRecovery, "Mất kết nối nhà. Đang tự xác minh lại."},
	msgAwaitFarm:           {noticeHint, "Chờ vị trí server và phiên nông trại."},
	msgAwaitQuantity:       {noticeHint, "Chờ server xác nhận đã dừng, rồi chọn lại số lượng."},
	msgInvalidQuantity:     {noticeError, "Số lượng hoặc vật phẩm không hợp lệ."},
	msgQuantityChanged:     {noticeError, "Tiến trình hoặc vị trí đã đổi. Chọn lại số lượng."},
	msgJournalChanged:      {noticeError, "Tiến trình đã đổi. F3 mở lại sổ."},
	msgSessionExpired:      {noticeRecovery, "Phiên đã hết. Đăng nhập lại."},
	msgIdentityMismatch:    {noticeError, "Tài khoản không khớp."},
	msgJournalSession:      {noticeError, "Phiên đã đổi. Kết nối lại trước khi mở sổ."},
	msgJournalSync:         {noticeError, "Không đồng bộ được sổ. F3 thử lại."},
	msgJournalClock:        {noticeError, "Server chưa đồng bộ đủ thời gian. F3 thử lại."},
	msgJournalPosition:     {noticeError, "Vị trí hoặc dữ liệu đã đổi. F3 mở lại."},
	msgOwnerMismatch:       {noticeError, "Không xác minh được chủ nông trại. Đăng nhập lại."},
	msgMapInvalid:          {noticeError, "Bản đồ chưa có dữ liệu server hợp lệ."},
	msgMapSession:          {noticeError, "Phiên đã đổi. Mở F4 lại sau khi nối di chuyển."},
	msgMapStop:             {noticeError, "Chưa có vị trí dừng / revision hợp lệ. Mở F4 lại."},
	msgMapChanged:          {noticeError, "Nông trại đã đổi. Mở F4 lại."},
	msgMapPosition:         {noticeError, "Vị trí hoặc phiên bản đã đổi. Mở F4 lại."},
	msgConnectingFarm:      {noticeRecovery, "Chưa kết nối được di chuyển. Đang tự xác minh lại."},
	msgWrongFarm:           {noticeError, "Kết nối farm không khớp."},
	msgMovementHelp:        {noticeHint, "Di chuyển bằng WASD hoặc phím mũi tên."},
	msgMovementLost:        {noticeRecovery, "Mất kết nối di chuyển. Đang tự xác minh lại."},
	msgCredentials:         {noticeError, "Tên 3–32 ký tự (chữ, số, _ hoặc -); mật khẩu 12–128 byte."},
	msgVerifyRefill:        {noticeRecovery, "Kết quả châm bình chưa khớp. Đang tự xác minh lại."},
	msgVerifyFurniture:     {noticeRecovery, "Đang tự xác minh giao dịch nội thất."},
	msgStaleSnapshot:       {noticeRecovery, "Server trả phiên bản cũ. Đang tự xác minh lại."},
	msgMissingArt:          {noticeError, "Không tải được asset nông trại. Kiểm tra thư mục assets."},
	msgLoginCanceled:       {noticeSession, "Đã hủy yêu cầu. Bạn có thể đăng nhập lại."},
	msgWarehouseRange:      {noticeHint, "Đến gần cửa kho rồi mở lại."},
	msgSelectionChanged:    {noticeError, "Trạng thái đã đổi. Chọn lại."},
	msgInteractionStop:     {noticeHint, "Dừng lại trước khi tương tác."},
	msgDataChanged:         {noticeError, "Dữ liệu đã đổi. Chọn lại."},
	msgFacilityChanged:     {noticeError, "Công trình đã đổi. Đến cửa và mở lại."},
	msgRefillStop:          {noticeHint, "Dừng lại và chờ đồng bộ trước khi châm bình."},
	msgCanFull:             {noticeHint, "Bình đã đầy."},
	msgRefillRange:         {noticeHint, "Đến gần cửa giếng hoặc bờ nước để châm bình."},
	msgRefillMoving:        {noticeHint, "Dừng di chuyển trước khi châm bình."},
	msgRefillChecked:       {noticeReceipt, "Đã đọc lại trạng thái nông trại từ server."},
	msgTradeSession:        {noticeError, "Phiên đã đổi. Kết nối lại kênh trước khi giao dịch."},
	msgTradeUnavailable:    {noticeError, "Server chưa xác nhận giao dịch theo phiên."},
	msgCounterChanged:      {noticeError, "Quầy hoặc vị trí đã đổi."},
	msgTownGate:            {noticeHint, "Đến cổng phố, dừng lại và chờ vị trí server."},
	msgTownLost:            {noticeRecovery, "Mất cập nhật vị trí phố. Đang tự kết nối lại đúng kênh."},
	msgVerifyChannel:       {noticeRecovery, "Chưa xác nhận kênh. Đang tự xác minh đúng kênh."},
	msgTownEntered:         {noticeHint, "Đã vào phố chung. F6 đổi kênh; E tại cổng để về."},
	msgVerifyReturn:        {noticeRecovery, "Chưa xác nhận về nông trại. Đang tự xác minh tiến trình."},
}

func (p *mmoPresentation) notify(id mmoNoticeID, args ...any) {
	spec := mmoNotices[id]
	text := spec.format
	if len(args) > 0 {
		text = fmt.Sprintf(text, args...)
	}
	p.publishNotice(mmoNoticeChanged{id: id, kind: spec.kind, text: text})
}

func (p *mmoPresentation) notifyText(kind mmoNoticeKind, text string) {
	p.publishNotice(mmoNoticeChanged{id: msgDynamic, kind: kind, text: text})
}

// Panels need the current text synchronously (including in receipt
// handlers). Only the last event of a tick reaches the expiring HUD.
func (p *mmoPresentation) publishNotice(n mmoNoticeChanged) {
	p.notice = n.text
	n.pending = true
	p.events.notice = n
}
