package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
// Reference: original pantry_withdraw_plan/accept, not a reconstruction.
// No Raylib window, online service, progress file, or actual player profile.
RAW_I :: [?]int{-1,0,2,5,6}
RAW_N :: [?]int{-1,0,1,99,100}
COUNTS :: [?]int{1,2,5,99}
total_increase :: proc(a,b:[r.Item]int)->int {
 n:=0;for i in r.Item {n+=max(0,b[i]-a[i])};return n
}
main :: proc(){
 for idx in 0..<len(r.TRADE_RECIPES) {for n in COUNTS {for fixture in 0..<15 {
  g:=r.new_game();g.demo_mode=true;g.panel=.Pantry;g.area=.Farm;g.level=4;g.day=4;g.coins=37
  g.player=r.FARM_CHEST_POS+{r.FARM_CHEST_RADIUS,0}
  rule:=r.TRADE_RECIPES[idx];first,last:=rule.materials[0],rule.materials[0]
  for i in r.Item {g.inv[i]=0;if i!=.None {g.stash[i]=800}}
  for a in rule.materials {if a.item!=.None {last=a}}
  switch fixture {
  case 1:for a in rule.materials{if a.item!=.None{g.inv[a.item]=a.count*n}}
  case 2:g.stash[first.item]=first.count*n-1
  case 3:g.stash[last.item]=last.count*n-1
  case 4:g.player.x+=0.25
  case 5:g.area=.Town
  case 6:g.level=max(0,rule.level-1)
  case 7:g.inv[rule.output]=r.INV_LIMIT-n+1
  case 8:g.inv[rule.output]=r.INV_LIMIT-n
  case 9:for a in rule.materials{if a.item!=.None{g.inv[a.item]=(a.count*n)/2}}
  }
  s:=r.Session{game=g,pantry_index=idx,pantry_batches=n}
  base:=r.pantry_withdraw_plan(&s.game,idx,n)
  r.pantry_withdraw_accept(&s)
  first_moved:=total_increase(g.inv,s.game.inv)
  armed0:=s.pantry_withdraw_review.status==.Ready
  switch fixture {
  case 10:s.game.inv[first.item]=1
  case 11:s.game.player.x+=0.25
  case 12:s.game.stash[last.item]=0
  case 13:s.game.inv[rule.output]=r.INV_LIMIT
  case 14:s.game.coins+=5
  }
  actual:=r.pantry_withdraw_plan(&s.game,idx,n)
  before2:=s.game.inv;r.pantry_withdraw_accept(&s);d2:=total_increase(before2,s.game.inv);armed2:=s.pantry_withdraw_review.status==.Ready
  before3:=s.game.inv;r.pantry_withdraw_accept(&s);d3:=total_increase(before3,s.game.inv);armed3:=s.pantry_withdraw_review.status==.Ready
  fmt.printf("move\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",idx,n,fixture,int(base.status),int(base.output),base.total,int(actual.status),first_moved,int(armed0),d2,int(armed2),d3,int(armed3),s.game.coins,s.game.inv[rule.output])
  for i in r.Item{fmt.printf("\t%d:%d:%d",base.amounts[i],s.game.inv[i],s.game.stash[i])};fmt.println()
 }}}
 for idx in RAW_I {for n in RAW_N {for pane in 0..<2 {
  g:=r.new_game();g.demo_mode=true;g.level=4;g.player=r.FARM_CHEST_POS;g.panel=.Pantry if pane==1 else .Processor
  p:=r.pantry_withdraw_plan(&g,idx,n);fmt.printfln("raw\t%d\t%d\t%d\t%d\t%d\t%d",idx,n,pane,int(p.status),int(p.output),p.total)
 }}}
}
