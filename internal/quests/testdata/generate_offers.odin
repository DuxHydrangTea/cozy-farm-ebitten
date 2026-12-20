package oracle
import f "cozy:cozy_farm"
import "core:fmt"
main :: proc(){
    for level in 0..=4 {for day in 1..=28 {for npc in 0..<2 {for slot in 0..<2 {
        g:=f.Game{day=day,level=level};q:=f.quest_offer(&g,npc,slot)
        fmt.printf("%d,%d,%d,%d,%d,%d,%d\n",level,day,npc,slot,int(q.item),q.qty,q.reward)
    }}}}
}