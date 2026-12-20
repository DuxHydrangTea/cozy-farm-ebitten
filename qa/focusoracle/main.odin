package oracle
import "core:fmt"
import rl "vendor:raylib"
import r "cozyref:cozy_farm"
kind :: proc(k:r.Target_Kind)->string{
 #partial switch k{case .Gate:return "gate";case .Stall:return "stall";case .NPC:return "npc";case .Festival_Board:return "festival"};return "none"
}
main :: proc(){
 for m in 0..<256{key:=r.Focus_Key_Edges{back=(m & 1)!=0,tab=(m & 2)!=0,reverse_tab=(m & 4)!=0,key_previous=(m & 8)!=0,key_next=(m & 16)!=0,pad_previous=(m & 32)!=0,pad_next=(m & 64)!=0,use=(m & 128)!=0};v:=r.focus_key_command(key);fmt.printfln("input %d %d",m,int(v))}
 stalls:=r.STALL_POS;days:=[4]int{1,7,14,28};times:=[4]f32{0,120,300,420}
 for day in days{for time in times{for anchor in 0..<9{for off in 0..<5{
  g:=r.new_game();g.demo_mode=true;g.area=.Town;g.day=day;g.clock=time
  centre:rl.Vector2;reach:f32
  if anchor==0{centre,reach=r.GATE_TOWN,85}else if anchor<=5{centre,reach=stalls[anchor-1],87}else if anchor<=7{centre,reach=r.npc_position(&g,anchor-6),r.Q_RADIUS}else{centre,reach=r.FESTIVAL_PLAZA_POINT,r.FESTIVAL_BULLETIN_REACH}
  // Strict floating NPC endpoints use half-pixel epsilon except at zero;
  // exact radii for the integer-placed gates, counters and board are tested.
  dist:=f32(0);switch off{case 1:dist=reach-.5;case 2:dist=reach+.5;case 3:dist=-reach+.5;case 4:dist=reach;if anchor==6||anchor==7{dist=38}}
  g.player=centre+rl.Vector2{0,dist};l:=r.focus_candidates(&g);fmt.printf("town %d %.0f %d %d %d",day,time,anchor,off,l.count)
  for e in l.entries[:l.count]{fmt.printf(" %s %d %.4f %.4f",kind(e.target.kind),e.target.index,e.point.x,e.point.y)};fmt.println()
 }}}}
}