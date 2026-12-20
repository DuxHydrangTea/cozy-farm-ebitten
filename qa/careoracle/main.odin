package oracle
import "core:fmt"
import r "cozyref:cozy_farm"

// Synthetic only. Run against tracked source R25 d496b901 (src/, no assets or saves).
main :: proc() {
    for i in 1..<len(r.ITEM_NAMES) {for direction in 0..<2 {for fixture in 0..<5 {
        g:=r.new_game();g.demo_mode=true;g.player=r.FARM_CHEST_POS
        item:=r.Item(i);deposit:=direction==1
        source,dest:=7,998
        if fixture==1 {source,dest=0,10};if fixture==2 {source,dest=9,999};if fixture==3 {source,dest=5,8}
        if fixture==4 {g.player.x+=96}
        if deposit {g.inv[item],g.stash[item]=source,dest} else {g.inv[item],g.stash[item]=dest,source}
        q:=r.storage_projection(&g,item,5,deposit);applied:=r.storage_transfer(&g,item,q.amount,deposit)
        fmt.printfln("chest\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",i,direction,fixture,q.limit,q.amount,int(applied),g.inv[item],g.stash[item])
    }}}
    for raw in 1..=5 {for fixture in 0..<6 {
        beast:=r.Beast(raw);item:=r.beast_product(beast)
        s:r.Session;s.game=r.new_game();g:=&s.game
        g.demo_mode=true;g.level=4;g.panel=.Animal_Care;g.player=r.pen_pos(beast)+{0,51};s.care_index=raw-1
        slots:=[4]int{0,3,7,9};for slot in slots {g.animals[slot]={kind=beast,progress=1}}
        g.inv[item],g.inv[.Fertilizer]=996,997
        if fixture==1 {g.inv[item]=999}
        if fixture==2 {g.inv[item],g.inv[.Fertilizer]=0,0}
        if fixture==5 {g.area=.Town}
        q:=r.care_collect_fit_quote(g,beast)
        if fixture==3 {g.inv[item]-=1}
        if fixture==4 {g.animals[7].progress=0.75}
        done:=r.care_collect_fit_apply(&s,q)==.Done
        repeated:=r.care_collect_fit_apply(&s,q)==.Done
        mask:=0
        for a,i in g.animals {if a.kind==beast && a.progress>=1 {mask|=1<<uint(i)}}
        fmt.printfln("pen\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",raw,fixture,q.ready,q.fit,q.left,int(done),int(repeated),g.inv[item],g.inv[.Fertilizer],mask)
    }}
}
