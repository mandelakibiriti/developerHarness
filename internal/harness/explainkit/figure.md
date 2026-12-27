## Placing parts by the numbers (isometric)

You cannot see the figure, so do not place by eye anything that shows a value. Name the function and the values; the harness computes where the parts go.

- `{"curve": "<f(x)>", "from": a, "to": b, "label": "...", "sub": "..."}`: the function drawn as a rail, from x = a to x = b. Write f(x) with x, numbers, + - * / ^, ( ) and sqrt, exp, log, abs, sin, cos. One curve per figure.
- `"on": x` on a solid: it rests on the curve at that x (give w, d, h; `r:"round"`, `top:"dome"` for a rider or bead).
- `"tangent": x, "len": L` on a beam: a bar along the slope at that x, L wide in x units.
- `"drop": x` on a beam: a post from the floor up to the curve at that x (a pin for a step taken, a flag for the next stop).
- The curve spans world x −100…100 and z 20…160 at y = 0 (`"y"` on the curve moves it back or forward). Place the base, rails and rulers in those units: a base about 230 × 60, 8 high, at z = 0.

Only straight and round parts exist: blocks, slabs, rods, discs, posts, beams, domes and this one curve. There are no spheres, bowls, hills, surfaces, liquids or terrain: a "ball in a bowl" comes out as a cylinder in a cup. Pick an instrument (a bench, a gauge, a rail with a rider, a ruler with pins) whose parts are those shapes.

Then a parts Table with columns Part, Stands for, Value shown: one row per labelled part, the first cell its exact label, and for a part placed with on, tangent or drop, the same x the figure uses. The harness checks both.

Example, for compound interest at 5% a year from $1000 (the figure shows year 10):

```
d1 = Diagram({"type":"isometric","title":"Savings rail","motion":"reveal","parts":[
 {"label":"Base","x":0,"y":0,"z":0,"w":230,"d":60,"h":8,"r":4,"tone":"dark"},
 {"label":"Growth rail","sub":"1000 · 1.05^x","curve":"1000*1.05^x","from":0,"to":20},
 {"label":"Coin rider","sub":"year 10: $1629","on":10,"w":14,"d":14,"h":8,"r":"round","top":"dome","focal":true,"tone":"accent"},
 {"label":"Slope bar","sub":"$79 a year at year 10","tangent":10,"len":6,"tone":"dark"},
 {"drop":5},{"drop":15},
 {"label":"Year ruler","x":0,"y":22,"z":8,"w":200,"d":10,"h":2,"items":[{"box":[0.02,0.2,0.98,0.8],"shape":"lines","n":21,"dir":"v"}]}]}, "Year 10 of 20: the rider is at $1629 and the bar's slope, $79 a year, is the growth that year.")
t1 = Table(["Part", "Stands for", "Value shown"], [["Base", "the bench everything sits on", "—"], ["Growth rail", "the balance f(x) = 1000 · 1.05^x", "years 0 to 20"], ["Coin rider", "the balance now", "year 10, $1629"], ["Slope bar", "how fast it grows: f′(x)", "at year 10, $79 a year"], ["Year ruler", "time in years", "0 to 20"]])
```
