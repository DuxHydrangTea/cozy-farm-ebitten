package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
// R25 trusted tracked source only; all stock and positions come from this fixture.
main :: proc(){
 days:=[7]int{1,4,7,8,15,21,28};counts:=[6]int{0,1,2,5,99,100}
 for day in days {for blend in r.Compost_Blend{for cnt in counts{for mode in 0..<6{
  g:=r.new_game();g.demo_mode=true;g.player=r.PROCESS_POS;g.panel=.Compost;g.day=day
  rec:=r.compost_recipe(blend);a,b:=rec.materials[0].item,rec.materials[1].item
  g.inv[a],g.inv[b],g.inv[.Fertilizer]=5,7,0
  switch mode{case 1:g.inv[a]=0;case 2:g.inv[b]=0;case 3:g.inv[.Fertilizer]=998;case 4:g.inv[a],g.inv[b]=1,1;case 5:g.inv[a],g.inv[b],g.inv[.Fertilizer]=101,99,600}
  q:=r.compost_quote(&g,blend,cnt);ok:=r.compost_make(&g,blend,cnt)
  fmt.printfln("crop %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d",day,int(blend),cnt,mode,int(q.status),q.max_batches,q.fertilizer_out,q.room_required,q.input_market_value,q.output_market_value,int(q.missing.item),q.shortages[0],q.shortages[1],q.remaining[0],q.remaining[1],int(q.depleted[0]),int(q.depleted[1]),int(ok),g.inv[a],g.inv[b],g.inv[.Fertilizer],g.coins)
 }}}}
 for recipe in r.TRADE_RECIPES {for mode in 0..<6{
  item:=recipe.output;g:=r.new_game();g.demo_mode=true;g.player=r.PROCESS_POS;g.panel=.Compost;g.inv[item]=1;g.inv[.Fertilizer]=0
  switch mode{case 1:g.inv[item]=0;case 2:g.inv[.Fertilizer]=998;case 3:g.inv[.Fertilizer]=999-r.compost_prepared_yield(item);case 4:g.player.x+=85;case 5:g.player.x+=86}
  y:=r.compost_prepared_yield(item);s:=r.compost_prepared_status(&g,item);ok:=r.compost_prepared_make(&g,item)
  fmt.printfln("dish %d %d %d %d %d %d %d %d",int(item),mode,y,int(s),int(ok),g.inv[item],g.inv[.Fertilizer],g.coins)
 }}
}