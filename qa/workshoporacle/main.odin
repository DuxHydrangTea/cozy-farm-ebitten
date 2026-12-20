package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
// R25 commit d496b901, synthetic model calls only. Mixed payout, range and stale/replay guards.
main :: proc() {
 for day in 1..=28 {for level in 0..<5 {for mixed in 0..<2 {for fixture in 0..<6 {
  g:=r.new_game();g.demo_mode=true;g.day=day;g.level=level;g.area=.Town;g.player=r.STALL_POS[3]+{130,0}
  for item in r.Item {if item!=.None {g.inv[item]=7}}
  switch fixture {
  case 1:for item in r.Item {g.inv[item]=0}
  case 2:g.player.x+=0.25
  case 3:g.inv[.Fertilizer]=998
  case 4:g.coins=r.TRADE_COIN_LIMIT-35
  case 5:g.order_claim_day=day
  }
  offer:=r.order_offer(&g);pay:=r.courier_payment(&g,offer.reward,offer.status,mixed==1)
  ok:=r.order_turn_in(&g,mixed==1);repeat:=r.order_turn_in(&g,mixed==1)
  fmt.printfln("order\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",day,level,mixed,fixture,int(offer.item),offer.amount,offer.base_unit,offer.reward,pay.coins,pay.fertilizer,int(pay.bag_full),int(ok),int(repeat),g.coins,g.inv[offer.item],g.inv[.Fertilizer],g.order_claim_day)
 }}}}
 for a in 0..<len(r.TRADE_RECIPES) {for b in 0..<len(r.TRADE_RECIPES) {for fixture in 0..<9 {
  g:=r.new_game();g.demo_mode=true;g.panel=.Processor;g.player=r.PROCESS_POS;g.level=4
  for item in r.Item {if item!=.None {g.inv[item]=20}}
  x,y:=2,3
  switch fixture {
  case 1:g.level=0
  case 2:for item in r.Item {g.inv[item]=0}
  case 3:g.inv[r.TRADE_RECIPES[a].output]=999
  case 4:g.player.x+=86
  case 5:x=6
  }
  q:=r.paired_batch_quote(&g,a,b,x,y)
  rv:r.Paired_Batch_Review
  open:=r.paired_batch_begin(&g,&rv,a,b,x,y)
  held:=r.paired_batch_confirm(&g,&rv,a,b,x,y)
  rv.wait_release=false
  if fixture==6 {g.inv[r.TRADE_RECIPES[a].materials[0].item]-=1}
  if fixture==7 {g.day+=1}
  if fixture==8 {g.inv[.Fertilizer]-=1}
  ok:=r.paired_batch_confirm(&g,&rv,a,b,x,y);again:=r.paired_batch_confirm(&g,&rv,a,b,x,y)
  fmt.printf("pair\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",a,b,fixture,int(q.status),int(open),int(held),int(ok),int(again))
  for item in r.Item {fmt.printf("\t%d:%d:%d:%d:%d",q.needs[item],q.produces[item],q.shortages[item],q.overflow[item],g.inv[item])}
  fmt.println()
 }}}
}
