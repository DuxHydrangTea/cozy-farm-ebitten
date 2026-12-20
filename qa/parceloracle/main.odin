package oracle
import "core:fmt"
import r "cozyref:cozy_farm"

// Only synthetic game structs from tracked Odin R25; no native window or persistence.
DAYS :: [?]int{1,2,3,4,7,8,14,21,28,29,999999,1000000,1000001}
ORDER_DAYS :: [?]int{2,3,7,8,29,999999,1000000,1000001}

setup :: proc(day,level:int)->r.Game {
 g:=r.new_game();g.demo_mode=true;g.day=day;g.level=level;g.area=.Town;g.player=r.STALL_POS[3]+{130,0}
 for item in r.Item {if item!=.None {g.inv[item]=9;g.stash[item]=91}}
 return g
}
pair :: proc(day,k:int)->[2]r.Item {
 if k==1 {return {.Bread,.Milk}}
 if day%2==1 {return {.Sunflower_Crunch,.Honey}}
 return {.Moon_Preserve,.Wool}
}
deliver :: proc(g:^r.Game,k:int)->bool {
 switch k {case 0:return r.order_turn_in(g,false);case 1:return r.order_turn_in(g,true);case 2:return r.breakfast_turn_in(g);case 3:return r.specialty_turn_in(g)}
 return false
}
quote :: proc(g:^r.Game,k:int)->(s:r.Order_Status,goods:[2]r.Item,base,pay:int) {
 if k==1 {
  p:=r.breakfast_parcel(g); if p.value!=0 {goods={.Bread,.Milk}}
  return p.status,goods,p.value,p.reward
 }
 p:=r.specialty_parcel(g); return p.status,p.goods,p.value,p.reward
}
main :: proc(){
 for day in DAYS {for level in 0..=4 {for k in 1..=2 {for fixture in 0..<11 {
  g:=setup(day,level);a:=pair(day,k);_,_,_,reward:=quote(&g,k)
  switch fixture {
  case 1:g.inv[a[0]]=0
  case 2:g.inv[a[1]]=0
  case 3:g.inv[a[0]]=0;g.inv[a[1]]=0;g.coins=-1
  case 4:g.coins=r.TRADE_COIN_LIMIT-reward
  case 5:g.coins=r.TRADE_COIN_LIMIT-reward+1
  case 6:g.order_claim_day=day+1;g.inv[a[0]]=0;g.coins=-1
  case 7:g.area=.Farm
  case 8:g.player.x+=0.25
  case 9:g.order_claim_day=day-1;g.inv[a[0]]=1;g.inv[a[1]]=1
  case 10:g.coins=-1
  }
  status,goods,base,pay:=quote(&g,k)
  ok:=deliver(&g,k+1);again:=deliver(&g,k+1)
  fmt.printfln("parcel\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",day,level,k,fixture,int(status),int(goods[0]),int(goods[1]),base,pay,int(ok),int(again),g.coins,g.order_claim_day,g.inv[a[0]],g.inv[a[1]])
 }}}}
 for day in ORDER_DAYS {for k in 0..<4 {for other in 0..<4 {
  g:=setup(day,4);ok:=deliver(&g,k);second:=deliver(&g,other)
  fmt.printf("shared\t%d\t%d\t%d\t%d\t%d\t%d\t%d",day,k,other,int(ok),int(second),g.coins,g.order_claim_day)
  for i in r.Item {fmt.printf("\t%d",g.inv[i])};fmt.println()
 }}}
}
