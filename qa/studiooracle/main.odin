package oracle
import "core:fmt"
import "core:os"
import r "cozyref:cozy_farm"

main :: proc(){
 if len(os.args)==2 && os.args[1]=="--plot-points" {for i in 0..<36 {p:=r.plot_pos(i);fmt.printfln("%d\t%.4f\t%.4f",i,p.x,p.y)};return}
 for level in 0..<5 {for fixture in 0..<7{
  g:=r.new_game();g.demo_mode=true;g.level=level
  if fixture>=1 {for i in 0..<len(g.plots) {if i%5==0{g.plots[i]={crop=.Wheat,growth=0.4}}}}
  if fixture>=2 {for i in 0..<len(g.plots) {if i%7==1{g.plots[i]={crop=.Berry,growth=1}}}}
  if fixture>=3 {g.animals[0]={kind=.Chicken};g.animals[1]={kind=.Chicken};g.animals[2]={kind=.Duck}}
  if fixture>=4 {g.animals[2].progress=1;g.animals[3]={kind=.Bee,progress=1}}
  if fixture>=5 {g.animals[4]={kind=.Bee,progress=1};g.animals[5]={kind=.Sheep,progress=1}}
  if fixture==6 {g.animals[6]={kind=.Cow,progress=1};g.animals[7]={kind=.Cow,progress=1}}
  for a,i in r.photo_farm_anchors(&g){fmt.printfln("farm\t%d\t%d\t%d\t%s\t%.4f\t%.4f",level,fixture,i,string(a.label),a.target.x,a.target.y)}
 }}
 times:=[5]f32{119,120,300,419.75,420}
 for day in 1..=28 {for t in times{for wanted in -1..=1{
  g:=r.new_game();g.demo_mode=true;g.area=.Town;g.day=day;g.clock=t
  if wanted>=0{r.npc_update(&g,0);_=r.quest_accept(&g,wanted,0);r.npc_open(&g,wanted);r.favor_track_toggle(&g,wanted,0)}
  track:=-1;if _,ok:=r.favor_track_record(&g);ok{track=g.guide.favor.npc}
  for a,i in r.photo_town_anchors(&g){fmt.printfln("town\t%d\t%.2f\t%d\t%d\t%d\t%s\t%.4f\t%.4f",day,t,wanted,track,i,string(a.label),a.target.x,a.target.y)}
 }}}
}
