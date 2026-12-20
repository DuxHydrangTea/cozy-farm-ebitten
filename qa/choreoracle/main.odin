package oracle
import "core:fmt"
import rl "vendor:raylib"
import r "cozyref:cozy_farm"
main :: proc(){
 for level in 0..<5 {for fixture in 0..<5{
  g:=r.new_game();g.demo_mode=true;g.level=level
  for &p,i in g.plots {kind:=r.Crop(1+i%7);if i%6!=0 {p.crop=kind;p.growth=1 if i%3!=0 else 0.375}}
  for &a,i in g.animals{b:=r.Beast(1+i%5);if g.level>=r.beast_unlock(b){a.kind=b;a.progress=1 if i%4!=0 else 0.5}}
  if fixture>=1 {g.inv[.Wheat]=999;g.inv[.Berry]=998;g.inv[.Egg]=999}
  if fixture>=2 {g.inv[.Fertilizer]=998}
  if fixture==3 {g.inv[.Fertilizer]=999;g.inv[.Honey]=999}
  if fixture==4 {g.area=.Town}
  v:=r.farm_chores_survey(&g);fmt.printf("survey\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",level,fixture,v.ready,v.growing,v.blocked,v.collectible,v.animal_ready,v.animal_collectible)
  for p in v.plots{fmt.printf("\t%d",int(p.state))}
  for j in 1..=5{p:=v.pens[r.Beast(j)];fmt.printf("\t%d:%d:%d",p.ready,min(p.product_room,p.fertilizer_room),p.collectible)};fmt.println()
  for raw in 0..<5{filter:=r.Farm_Chore_Filter(raw)
   fmt.printf("board\t%d\t%d\t%d",level,fixture,raw)
   for i in 0..<36 {d:=r.Farm_Chores{filter=filter,plot=i,pen=r.Beast(1+i%5)};m:=r.farm_chores_selected_marker(&g,&d)
    id:=-1;if m.target.kind==.Plot{id=m.target.index};if m.target.kind==.Pen{id=100+m.target.index}
    x,y:=-1,-1;if raw!=4 && r.farm_chores_match(v.plots[i].state,filter){x=r.farm_chores_next_plot(&v,filter,i,1,0);y=r.farm_chores_next_plot(&v,filter,i,0,-1)}
    fmt.printf("\t%d:%d:%d",id,x,y)
   };fmt.println()
  }
 }}
 points:=[?][2]rl.Vector2{{r.BED_POS+{0,-100},r.BED_POS+{0,38}},{r.STALL_POS[0]+{0,-65},r.STALL_POS[0]+{0,52}},{r.FOUNTAIN_POS+{-95,0},r.FOUNTAIN_POS+{95,0}},{{285,420},r.FARM_CHEST_POS},{{0,0},{60,60}},{r.STALL_POS[3]+{0,100},r.STALL_POS[3]}}
 for pair,i in points{area:=r.Area.Farm if i==0||i==3||i==4 else r.Area.Town;rr:=r.walk_route_find(area,pair[0],pair[1]);p:=rl.Vector2{};if rr.count>0{p=rr.points[rr.count-1]}
  fmt.printfln("route\t%d\t%d\t%.3f\t%.3f\t%.3f\t%.3f\t%d\t%d\t%.3f\t%.3f",i,int(area),pair[0].x,pair[0].y,pair[1].x,pair[1].y,int(rr.found),int(r.walk_route_segment_clear(area,pair[0],pair[1])),p.x,p.y)
 }
}
