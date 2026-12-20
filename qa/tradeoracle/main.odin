package oracle
import "core:fmt"
import r "cozyref:cozy_farm"

main :: proc() {
    for day in 1..=28 {
        fmt.printf("market\t%d",day)
        for i in 0..<len(r.ITEM_NAMES) {fmt.printf("\t%d",r.market_quote(r.Item(i),day))}
        fmt.println()
    }
    for season in 0..<4 { for level in 0..<5 { for crop in 1..=7 { for fixture in 0..<3 {
        g:=r.new_game();g.demo_mode=true;g.day=1+season*7;g.level=level
        g.coins=24 if fixture==0 else 0 if fixture==1 else 999
        item:=r.crop_seed(r.Crop(crop));g.inv[item]=998 if fixture==2 else 0
        n:=r.trade_seed_count(&g,item,5);ok:=r.buy_seed(&g,item,n)
        fmt.printfln("seed\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d",g.day,level,int(item),fixture,n,int(ok),g.inv[item],g.coins)
    }}}}
}