package oracle
import "core:fmt"
import r "cozyref:cozy_farm"
row :: proc(g:^r.Game,mode:int,needle:string) {
 v:=r.bag_search_list(g,needle);norm:=r.bag_search_normalize(needle);q:=r.bag_find_compile(r.bag_search_value(&norm))
 fmt.printf("%d\t%s\t%d",mode,needle,v.count)
 for id in v.items[:v.count] {fmt.printf("\t%d:%d:%d",int(id),g.inv[id],r.bag_find_rank(id,&q))}
 fmt.println()
}
main :: proc(){
 samples:=[?]string{"","    ","egg","  EGG  ","eGg","seed","ee","hat","hạt","Lua mi","lúa mì","lua hat","mật ong","ĐẬU","seeds","crops","animals","crafted","supplies","hạt giống","nông sản","chăn nuôi","chế biến","vật tư","min 3","max 2","min 3 max 6","max 1 min 9","min","max one","min 0004","min 1000","wheat min 1","seeds min 4","ít nhất 3","tối đa 4","seeds hạt","wheat_Seed","wheat-seed","eg!g","seed seed seed seed seed seed seed 999999999"}
 for mode in 0..<3 {
  g:=r.new_game();for i in 1..<len(r.ITEM_NAMES){item:=r.Item(i);n:=i%9+1;if mode==1&&i%2==0{n=0};if mode==2{n=0};g.inv[item]=n;g.stash[item]=99}
  for s in samples{row(&g,mode,s)}
  for i in 1..<len(r.ITEM_NAMES){item:=r.Item(i);row(&g,mode,string(r.item_name(item)));row(&g,mode,r.chest_vi_item(item))}
 }
}
