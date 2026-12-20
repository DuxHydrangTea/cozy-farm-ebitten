package oracle
import "core:fmt"
import "core:os"
import r "cozyref:cozy_farm"

row :: proc(name:string,g:^r.Game) {
    ready:=0
    for p in g.plots[:r.plot_capacity(g.level)] { if p.crop!=.None && p.growth>=1 {ready+=1} }
    fmt.printfln("%s\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%d\t%.6f\t%d",name,g.day,g.coins,g.inv[.Wheat_Seed],g.inv[.Wheat],ready,g.clock,g.player.x,g.player.y,int(g.plots[0].crop),g.plots[0].growth,int(g.plots[0].fertilized))
}

main :: proc() {
    // Fixed synthetic progress only. Save payload is printed, never read from disk.
    if len(os.args)==2 && (os.args[1]=="--v6" || os.args[1]=="--v7") {
        g:=r.new_game();g.coins=37;g.day=2;g.clock=12.5;g.inv[.Wheat]=3;g.stash[.Fertilizer]=4
        g.plots[0]={crop=.Wheat,growth=.5}
        if os.args[1]=="--v7" {r.field_set_id(&g.field_cells,0,r.field_id({30,30}))}
        data,status:=r.save_payload(&g);if status!=.OK{panic("synthetic fixture is invalid")}
        defer delete(data)
        fmt.print(string(data));return
    }
    g:=r.new_game(); g.demo_mode=true
    row("new",&g)
    r.start_sleep(&g); row("sleep_before_dusk",&g)
    r.player_move_step(&g,{1,0},0.1,r.WALKING_SPEED); row("walk_east",&g)
    g.player=r.BED_POS+{0,25}
    for _ in 0..<60 {r.player_move_step(&g,{0,-1},1.0/60.0,r.WALKING_SPEED)}
    row("wall_bed",&g)
    // Direct plot calls isolate the balances from the separately tested navigation.
    g.player=r.FARM_START
    r.farm_plot(&g,6,.Wheat_Seed); row("locked_plot",&g)
    for i in 0..<6 {r.farm_plot(&g,i,.Wheat_Seed)}
    row("six_sown",&g)
    r.world_step(&g,42); row("half_wheat",&g)
    r.farm_plot(&g,0,.None); row("refuse_unripe",&g)
    r.world_step(&g,42); row("ripe",&g)
    g.inv[.Wheat]=r.INV_LIMIT; r.farm_plot(&g,0,.None); row("bag_full",&g)
    g.inv[.Wheat]=0
    for i in 0..<6 {r.farm_plot(&g,i,.None)}
    row("harvest_six",&g)
    r.world_step(&g,r.DUSK-g.clock+1); g.player=r.BED_POS; r.start_sleep(&g); row("next_day",&g)

    g=r.new_game();g.demo_mode=true;g.clock=r.DUSK-1
    r.farm_plot(&g,0,.Wheat_Seed);r.world_step(&g,4);row("cross_dusk",&g)
    r.world_step(&g,130); row("clock_capped",&g)
    g=r.new_game();g.demo_mode=true;g.inv[.Fertilizer]=1
    r.farm_plot(&g,0,.Wheat_Seed);r.farm_plot(&g,0,.Fertilizer);r.world_step(&g,42);row("fert_42",&g)
    g=r.new_game();g.demo_mode=true;g.day=r.LAST_PLAYABLE_DAY;g.clock=r.DAY_LENGTH;r.start_sleep(&g);row("last_day",&g)
}