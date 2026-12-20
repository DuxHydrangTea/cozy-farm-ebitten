package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
main :: proc() {
 targets:=[2]int{0,17}
 for raw in 1..=5 {for slot in targets {for k in 0..<20 {
  b:=r.Beast(raw);other:=r.Beast(1+raw%5);g:=r.new_game();g.demo_mode=true;g.level=4;g.player=r.pen_pos(b)+{90,0}
  a:=&g.animals[slot];g.animals[0]={kind=b};g.animals[3]={kind=b,progress=1};g.animals[17]={kind=b};g.animals[4]={kind=other}
  g.animal_roster_revision=37
  switch k {
  case 1:g.player.x+=0.25
  case 2:g.area=.Town;a.progress=1
  case 3:g.player.x+=1;a.feed=1
  case 4:a.progress=0.5
  case 5:a.progress=0.9995
  case 6:g.level=0
  case 7:a.kind=other
  case 8:a.progress=1;a.feed=1
  case 9:g.area=.Town
  }
  roster:=r.animal_rehome_roster(&g,b);roster_mask:=0;for idx in roster.slots[:roster.count]{roster_mask|=1<<uint(idx)}
  s:=r.animal_rehome_status(&g,b,slot);token,pre:=r.animal_rehome_preview(&g,b,slot)
  switch k {
  case 10:g.animal_roster_revision+=1
  case 11:a.kind=other
  case 12:a.progress=1
  case 13:a.feed=2
  case 14:a.progress=0.2
  case 15:g.player.x+=1
  case 16:g.inv[.Wheat]+=1
  case 17:g.level=0
  case 18:g.animal_roster_revision+=1;a.progress=1
  case 19:g.animals[3].progress=0.95
  }
  review:=r.animal_rehome_review_status(&g,token);ok:=r.animal_rehome_confirm(&g,&token);repeat:=r.animal_rehome_confirm(&g,&token)
  after_mask:=0;for animal,i in g.animals {if animal.kind==b {after_mask|=1<<uint(i)}}
  fmt.printfln("%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",raw,slot,k,roster_mask,int(s),int(pre),int(review),int(ok),int(repeat),after_mask,g.animal_roster_revision,g.coins,g.inv[.Wheat])
 }}}
}
