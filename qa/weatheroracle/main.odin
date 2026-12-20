package oracle
import "core:fmt"
import "core:math"
import r "cozyref:cozy_farm"
// Genuine R25 seeds and at-rest viewport positions. No window/context required.
main :: proc(){
 for p,i in r.weather_particle_seeds()^{
  for weather in 0..<2{x,y:=p.x,p.y;if weather==1{x+=math.sin(f32(i))*.025}
   px:=int(math.floor((x-math.floor(x))*960));py:=int(math.floor((y-math.floor(y))*600))
   if px>42 && px<910 && py>100 && py<427 {fmt.printfln("%d %d %d %d",weather,i,px,py)}
  }
 }
}