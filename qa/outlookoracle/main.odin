package oracle
import "core:fmt"
import "core:os"
import r "cozyref:cozy_farm"
// All states are synthetic, original production forecasts are never asked to save.
main :: proc(){
 if len(os.args)==2 && os.args[1]=="--terminal-goals" {terminal_goals();return}
 days:=[8]int{1,2,6,7,14,22,r.LAST_PLAYABLE_DAY-2,r.LAST_PLAYABLE_DAY}
 items:=[10]r.Item{.Wheat,.Berry,.Fertilizer,.Egg,.Milk,.Honey,.Bread,.Wool_Cake,.Wheat_Seed,.None}
 for day in days{for item in items{for mode in r.Market_Outlook_Lot_Mode{for m in 0..<6{
  g:=r.new_game();g.demo_mode=true;g.day=day;g.inv[item]=9;g.stash[item]=888;g.coins=64
  switch m{case 1:g.inv[item]=0;case 2:g.inv[item]=3;case 3:g.coins=r.TRADE_COIN_LIMIT-23;case 4:g.coins=r.TRADE_COIN_LIMIT;case 5:g.inv[item]=999;g.coins=r.TRADE_COIN_LIMIT-150}
  v:=r.market_outlook(&g,item);p:=r.market_lot_preview(&g,&v,mode)
  fmt.printf("market %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d",day,int(item),int(mode),m,v.count,v.best,v.bag,int(p.valid),int(p.flat),p.count,p.quantity,p.today_value,p.best_value,p.gain,p.wait_days,p.today_sellable,p.today_sellable_coins,p.best_sellable,p.best_sellable_coins,p.wallet_day,p.wallet_wait,p.wallet_units,p.wallet_payout,int(p.today_over),int(p.best_over))
  for z in v.days{fmt.printf(" %d %d %d",z.day,z.unit,int(z.peak))};fmt.println()
 }}}}
 for l in 0..=4{for target in 0..=5{for m in 0..<6{
  g:=r.new_game();g.demo_mode=true;g.level=l;g.day=1
  switch m{
  case 1:g.inv[.Bread]=1;g.inv[.Wheat]=3;g.stash[.Wheat]=90
  case 2:g.inv[.Cheese]=2;g.inv[.Egg]=6;g.coins=500;g.stash[.Wool_Cake]=1
  case 3:for it in r.Item{if it!=.None{g.inv[it]=99}};g.coins=8_000
  case 4:g.day=2;g.inv[.Wheat]=5;g.inv[.Egg]=2;g.stash[.Fertilizer]=660
  case 5:g.day=2;g.inv[.Honey]=1;g.inv[.Wool]=1;g.stash[.Wheat]=5;g.coins=1
  }
  v:=r.land_plan_view(&g,target)
  fmt.printf("land %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d",l,target,m,int(v.valid),int(v.achieved),int(v.next),v.target,v.coin_cost,v.coin_gap,v.plots_now,v.plots_target,v.animals_now,v.animals_target,v.wheat_now,v.wheat_target)
  for it in r.Item{fmt.printf(" %d %d",v.direct[it],v.raw[it])}
  for n in v.needs{fmt.printf(" %d %d %d %d %d %d %d",int(n.item),n.required,n.bag,n.chest,n.seek,n.held,n.keep_gap)}
  for z in r.Beast{fmt.printf(" %d %d",v.pens_now[z],v.pens_target[z])}
  fmt.printf(" %d\n",int(v.goal))
 }}}
}
terminal_goals :: proc(){
 species:=[2]r.Beast{.Bee,.Sheep};for b in species {for m in 0..<15{
  g:=r.new_game();g.demo_mode=true;g.level=4;g.day=1;g.coins=0
  for i in r.Item{g.inv[i]=0;g.stash[i]=0};for &a in g.animals{a={}}
  if b==.Sheep{g.inv[.Honey]=1}
  switch m{
  case 0:
  case 1:g.coins=12000
  case 2:for &a in g.animals{a.kind=.Chicken}
  case 3:g.animals[0]={kind=b}
  case 4:g.animals[0]={kind=b};g.inv[.Berry]=1
  case 5:g.animals[0]={kind=b,feed=10,progress=.25}
  case 6:g.animals[0]={kind=b,progress=1}
  case 7:g.animals[0]={kind=b,progress=1};g.inv[.Fertilizer]=999
  case 8:g.animals[0]={kind=b,progress=.25}
  case 9:g.animals[0]={kind=b,progress=.25};g.inv[.Berry]=1
  case 10:g.animals[0]={kind=b,progress=.9999}
  case 11:g.animals[0]={kind=b};g.animals[1]={kind=b,feed=10}
  case 12:g.animals[0]={kind=b};g.animals[1]={kind=b,feed=10};g.inv[.Wheat]=1;g.inv[.Berry]=1
  case 13:if b==.Bee{g.stash[.Honey]=1}else{g.stash[.Wool]=1}
  case 14:g.animals[0]={kind=b,progress=1};g.inv[.Fertilizer]=998
  }
  fmt.printfln("terminal %d %d %d",int(b),m,int(r.land_plan_view(&g,4).goal))
 }}
 for m in 0..<7{g:=r.new_game();g.demo_mode=true;g.level=4;g.day=1;g.coins=0;g.inv[.Honey]=1;g.inv[.Wool]=1
  switch m{case 0:g.inv[.Wheat]=0;case 1:g.inv[.Wheat]=1;g.stash[.Wheat]=1;case 2:g.inv[.Wheat]=2;case 3:g.stash[.Wool_Cake]=1;case 4:g.inv[.Wool_Cake]=1;case 5:g.inv[.Wool_Cake]=1;g.coins=r.TRADE_COIN_LIMIT;case 6:g.inv[.Wool_Cake]=1;g.coins=r.TRADE_COIN_LIMIT-r.sell_price(&g,.Wool_Cake)}
  fmt.printfln("terminal 0 %d %d",m,int(r.land_plan_view(&g,4).goal))
 }
}