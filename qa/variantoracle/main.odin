package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
// Synthetic in-memory trades, no saves, rendering, or global profile.
open_market :: proc(day:int)->r.Game{g:=r.new_game();g.demo_mode=true;g.day=day;g.panel=.Market;g.area=.Town;g.player=r.STALL_POS[3];g.coins=20;for i in r.Item{g.inv[i]=0;g.stash[i]=0};return g}
sell :: proc(g:^r.Game, item:r.Item, batch:int, surplus:bool)->(found:bool,n:int,blocked:bool,sale:r.Trade_Receipt,v:r.Trade_View){
 v={panel=.Market,focus=-1,surplus_only=surplus};menu:=r.trade_menu(g,batch,.All,surplus)
 for i in 0..<menu.count {row:=menu.rows[i];if row.item!=item{continue}
  found=true;n=row.count;blocked=row.reason!=""
  r.trade_focus_select(&v,&menu,i,g.level);sale=r.trade_dispatch(g,&v,&menu,6,batch,false,true,true,-1);return
 };return
}
main :: proc(){
 days:=[6]int{1,2,7,8,19,28};levels:=[3]int{0,2,4};items:=[8]r.Item{.Wheat,.Berry,.Egg,.Milk,.Wool,.Bread,.Fertilizer,.Wool_Cake}
 for day in days {for lev in levels{for it in items{for m in 0..<6{
  g:=open_market(day);g.level=lev;g.inv[it]=12;g.stash[it]=800
  switch m{case 1:g.inv[it]=0;case 2:g.inv[it]=2;case 3:g.order_claim_day=day;case 4:g.coins=r.TRADE_COIN_LIMIT-r.sell_price(&g,it);case 5:g.coins=r.TRADE_COIN_LIMIT}
  h:=r.trade_keep_advice(&g,it);c:=r.courier_sale_reserve(&g,it);sp:=r.market_surplus_count(&g,it)
  found,n,blocked,sale,_:=sell(&g,it,5,true)
  fmt.printfln("spare %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d",day,lev,int(it),m,h.upgrade,h.recipe,h.starter,c.needed,sp,int(found),n,int(blocked),int(sale.kind==.Sell),sale.count,sale.total,g.inv[it],g.coins)
 }}}}
 deed_days:=[7]int{1,2,4,7,14,25,r.LAST_PLAYABLE_DAY}
 for day in deed_days{for lev in 0..=4{for m in 0..<7{
  g:=r.new_game();g.demo_mode=true;g.day=day;g.area=.Town;g.panel=.Tools;g.player=r.STALL_POS[2]+{130,0};g.level=lev;g.coins=12000
  for i in r.Item{if i!=.None{g.inv[i]=99}}
  initial:=r.courier_deed_quote(&g)
  switch m{case 1:if initial.item!=.None{g.inv[initial.item]=initial.needs[initial.item]-1}
  case 2:if initial.price>0{g.coins=initial.price-1}
  case 3:g.order_claim_day=day
  case 4:g.player.x+=.25
  case 5:if initial.price>0{g.coins=initial.price;for it in r.Item{if initial.needs[it]>0{g.inv[it]=initial.needs[it]}}}
  case 6:g.inv[.Fertilizer]=0;g.stash[.Fertilizer]=999}
  v:=r.courier_deed_quote(&g);ok:=r.courier_deed_buy(&g,v.item);again:=r.courier_deed_buy(&g,v.item)
  fmt.printf("deed %d %d %d %d %d %d %d %d %d %d %d %d %d",day,lev,m,int(v.item),v.order_units,v.price,v.discount,int(v.reason!=""),int(ok),int(again),g.level,g.order_claim_day,g.coins)
  for it in r.Item{fmt.printf(" %d %d",v.needs[it],g.inv[it])};fmt.println()
 }}}
 bought_items:=[3]r.Item{.Egg,.Wheat,.Wool_Cake};dl:=[2]int{2,12};sizes:=[2]int{1,5}
 for day in dl{for it in bought_items{for batch in sizes{for m in 0..<6{
  g:=open_market(day);g.inv[it]=5
  _,_,_,sale,v:=sell(&g,it,batch,false)
  switch m {case 1:g.coins=sale.total-1;case 2:g.inv[it]=r.INV_LIMIT-sale.count+1;case 3:g.day+=1;case 4:g.inv[it]=r.INV_LIMIT-sale.count;case 5:g.coins=sale.total}
  valid:=r.market_buyback_valid(&g,&v);rev:=r.market_buyback_action(&g,&v);armed:=v.buyback.armed;after:=r.market_buyback_action(&g,&v);again:=r.market_buyback_action(&g,&v)
  fmt.printfln("back %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d",day,int(it),batch,m,sale.count,sale.total,int(valid),int(rev.kind==.Buyback),int(armed),int(after.kind==.Buyback),after.count,after.total,int(again.kind==.Buyback),g.inv[it],g.coins)
 }}}}
}