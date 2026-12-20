package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
// Synthetic R22 pickup exercised at R25 source d496b901; no player files or UI required.
main :: proc() {
 days:=[8]int{1,5,7,8,14,15,22,1000000}
 for day in days {for stock in 0..<3 {for f in 0..<20 {
  s:r.Session;g:=&s.game;g^=r.new_game();g.demo_mode=true;g.day=day;g.player=r.FARM_CHEST_POS;g.panel=.Field_Prep
  p:=&s.field_prep;p.kept=true;p.back=.Chest;p.day=day;p.plan.focus=.Wheat
  p.plan.plots[.Wheat],p.plan.plots[.Berry]=3,2;p.plan.fertilized[.Wheat],p.plan.fertilized[.Berry]=1,1
  g.inv[.Wheat_Seed],g.inv[.Berry_Seed],g.inv[.Fertilizer]=0,0,0;g.stash[.Wheat_Seed],g.stash[.Berry_Seed],g.stash[.Fertilizer]=3,2,2
  if stock==1 {g.inv[.Wheat_Seed]=1;g.stash[.Berry_Seed]=1}
  if stock==2 {g.inv[.Berry_Seed]=2;g.stash[.Wheat_Seed]=1;g.stash[.Fertilizer]=0}
  switch f {
  case 1:p.day=day+1 if day<1000000 else day-1
  case 2:g.day=day+1 if day<1000000 else day-1
  case 3:g.player.x+=95.25
  case 4:p.back=.Calendar
  case 5:s.chest_review.armed=true
  case 6:p.kept=false
  case 7:g.inv[.Wheat_Seed],g.inv[.Berry_Seed],g.inv[.Fertilizer]=3,2,2
  case 8:p.plan.plots[.Wheat]=8
  case 9:g.stash[.Wheat_Seed]=0
  }
  q:=r.field_prep_pickup_plan(&s);open:=r.field_prep_pickup_begin(&s);held:=r.field_prep_pickup_confirm(&s)
  switch f {
  case 10:g.stash[.Berry_Seed]+=1
  case 11:g.inv[.Egg]+=1
  case 12:g.player.x+=0.25
  case 13:g.day=day+1 if day<1000000 else day-1
  case 14:p.done_plain[.Wheat]+=1
  case 15:g.save_profile="synthetic-other"
  case 16:g.coins+=1
  case 17:r.field_prep_pickup_cancel(&s)
  case 18:g.stash[.Fertilizer]+=1
  case 19:p.plan.focus=.Berry
  }
  s.field_prep.pickup.wait_release=false
  done:=r.field_prep_pickup_confirm(&s);again:=r.field_prep_pickup_confirm(&s)
  fmt.printf("%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",day,stock,f,int(q.status),int(q.phase),q.total,q.kinds,int(open),int(held),int(done),int(again))
  for item in r.Item {fmt.printf("\t%d:%d:%d",q.amounts[item],g.inv[item],g.stash[item])};fmt.println()
 }}}
}
