# Power Sentinel enclosure (ESP32-C3 Super Mini, no pins soldered)

A small 2-colour case for a bare ESP32-C3 Super Mini that is powered only through its
USB-C port. The lid has a lightning bolt in white/translucent PLA that goes all the way
through the lid. The bolt sits over the blue GPIO8 status LED, so the heartbeat flash
lights it up. An opaque baffle under the lid keeps the always-on red power LED out of
the bolt.

Closed size: **26.8 x 22.4 x 10.0 mm**. The USB-C opening is in one end wall.

## Files

| File | What it is |
|---|---|
| `enclosure.scad` | Parametric OpenSCAD source. All board dimensions and tolerances are named variables at the top. Choose the part with `-D 'part="base"'`, `"lid"`, `"bolt"`, `"assembly"` (lid on base with a ghost board) or `"board"` (board model only). `"lid_top"` and `"lid_under"` are used only for previews. |
| `base.stl` | The tray. Print it upright on its flat bottom. |
| `lid.stl` | The lid, already **top face down** (z = 0 is the outer top surface). It includes the clamp lips, snap bumps, poke holes, guide tubes and light baffle. |
| `bolt.stl` | The lightning-bolt insert. It uses the same coordinate frame as `lid.stl` and exactly fills the bolt-shaped cut in the lid. |
| `preview-*.png` | Renders: the assembly (exploded cutaway through the blue LED, seen from the 5V/RST side, so the USB end is on the right), the lid seen from the top, the base, and the lid underside as printed. |
| `tools/check_enclosure.py` | Geometry checks: watertightness, bolt/lid fit, LED coverage, direct and single-bounce red-light paths, board clearance, USB plug fit and overhangs. It reads every dimension from `enclosure.scad` (the `PARAMS` echo line), so it follows your edits. |

Rebuild the files:

```sh
openscad --backend=manifold -D 'part="base"' -o base.stl enclosure.scad
openscad --backend=manifold -D 'part="lid"'  -o lid.stl  enclosure.scad
openscad --backend=manifold -D 'part="bolt"' -o bolt.stl enclosure.scad
uv run --with trimesh --with numpy --with manifold3d --with scipy --with shapely --with networkx --with rtree \
    python3 tools/check_enclosure.py
```

If you pass overrides on the command line instead of editing the file, give the checker the same ones and let it rebuild the parts, for example `python3 tools/check_enclosure.py -D pcb_t=1.2 --build`.

## Printing (Bambu Lab with AMS, 0.4 mm nozzle, PLA)

- Layer height: **0.2 mm** (recommended for the lid). The lid's top face prints against the plate, so a finer layer height doesn't improve how the bolt looks. It only adds colour swaps (see below). 0.16 mm is fine for the base.
- **No supports.** The base prints upright. The bridge over the USB opening is 13.2 mm, which a Bambu printer bridges cleanly. The lid prints top face down, and everything on it points up.
- Walls: 4 or more perimeters. The side walls are 2.0 mm, the floor 1.6 mm and the lid top plate 1.8 mm.
- Wall generator: **Arachne** (Process > Quality > Wall generator). The lid has a 0.58 mm web between the RST hole and the bolt, and Arachne prints it as one variable-width line instead of dropping it.
- Orientation: leave the STLs as they load. The base stands on its bottom. The lid and bolt lie top face down, so the bolt is flush and sharp on the build-plate side.
- A smooth or textured PEI plate both work. The top of the lid is the face that touched the plate.

### Making the lid two-colour in Bambu Studio

1. Import **`lid.stl` and `bolt.stl` together**: select both files in one *Import* dialog, or drag both in at once.
2. When Bambu Studio asks *"Load these files as a single object with multiple parts?"*, answer **Yes**. The two parts share one coordinate frame, so the bolt lands exactly in its cut.
3. In the object list, expand the object. Set **filament 1** (opaque dark PLA, such as black) on the `lid` part and **filament 2** (white, natural or translucent PLA) on the `bolt` part.
4. Import `base.stl` as its own object with **filament 1**. It can share the plate with the lid.
5. Slice. The bolt goes through the whole 1.8 mm plate, so each of the first 9 layers (at 0.2 mm) has one filament swap. That is about 9 swaps and a few grams of purge plus the prime tower, which is more than the parts themselves weigh (about 4 g). At 0.16 mm it would be 11 swaps. To get spare lids, print 2-4 on the same plate: they share the swaps. Do not shorten the bolt to save swaps. A black skin over it would block the LED.

**The lid filament must be opaque** (black or another dark solid colour, not silk or translucent). Light should leave the case only through the bolt. A translucent lid would glow red from the power LED. Natural or translucent PLA gives the brightest bolt, and white gives a softer glow.

## Assembly

1. Hold the board component side up and tilt it so the USB-C receptacle goes into the end-wall opening first. Then lower the antenna end. The PCB end rests against the USB wall, and two small crush ribs at the far end take up the length tolerance.
2. Push the lid in with the bolt toward the antenna end. A small tab on the lid only fits the slot in the antenna-end wall, so the lid cannot go on backwards. Press until it clicks. The lips land on the bare PCB edges, clamping the board between them and the support rails.
3. To open, put a small flat screwdriver in the notch in the antenna-end wall and lift.

**Print a test lid first.** The snap bumps have 0.10 mm of interference. If the lid is very hard to press on, or a lip cracks, reprint the lid and base with `snap_p = 0.20`. If it falls off, use `snap_p = 0.30`.

**Buttons:** use a 0.8-1.0 mm paperclip through the two holes beside the bolt.

- The hole **inside the crook of the bolt** (toward the 5V/3V3 edge) is **RST**, which reboots the board.
- The other hole is **BOOT** (GPIO9). To recover a bad flash: hold BOOT, plug in USB, release BOOT, then flash over USB.

**Factory reset:** the firmware's 10-second factory reset needs an optional push button soldered between **GPIO0** and GND. This pinless board has no such button, and RST only reboots. To get back into setup mode, erase the flash and flash again over USB (from the repo root). Hold BOOT while plugging in if the port does not appear.

```sh
pio run -e wifiduino32c3 -t erase -d microcontroller
pio run -e wifiduino32c3 -t upload -d microcontroller
```

## Measure your board first (calipers)

Super Mini clones vary. Check these values and change the matching variable in `enclosure.scad`, then re-export:

| Measure | Variable | Default | Why it matters |
|---|---|---|---|
| PCB thickness | `pcb_t` | 1.00 | **Most important.** The lid clamps the PCB, so this sets the lid height. A thicker PCB leaves the lid proud and the snap may not engage. A thinner one lets the board rattle. Values seen: 0.8-1.2. |
| PCB length (USB edge to antenna edge, without the USB shell) | `pcb_l` | 22.52 | Cavity length. A 22.52 board has 0.10 mm of free play before the antenna-end crush ribs. Up to about 22.7 fits by crushing the ribs (or shave them with a knife). For anything longer, such as a leftover panel-break nub, raise `clr_x` by the excess. |
| PCB width | `pcb_w` | 18.00 | Cavity width. Gap is `clr_y` per side. |
| USB shell height above the PCB, and how far it sticks out past the PCB edge | `usb_h`, `usb_overhang` | 3.26 / 1.5 | The opening is sized for overhangs of 1.0-2.0 mm and a 12.5 x 7.0 mm plug overmold (`plug_w`, `plug_h`). |
| Button plunger centres (from the USB edge and the BOOT-side edge) | `btn_boot`, `btn_rst` | (8.73, 6.14) / (8.73, 11.83) | Poke-hole positions. The RST hole is deliberately moved `rst_shift` = 0.2 mm away from the blue LED, to (8.57, 11.71), so the bolt can cover the LED. Check that this point is still within about 0.4 mm of the RST plunger centre on your board. |
| Blue LED (labelled IO8) centre | `led_blue` | (11.13, 13.63) | The bolt must cover it. If it is more than about 0.3 mm off, move `bolt_pts` with it and re-run the checks. |
| Red LED (labelled PWR) centre | `led_red` | (5.2, 3.0) | Must stay away from the bolt. |
| Height of the buttons and the LDO (the 5-pin part near the BOOT button) | `btn_h`, `ldo_h` | 2.0 / 1.45 | The light baffle steps down to 1.5 mm above the PCB, and steps up over these parts. Any other part taller than 1.0 mm (`unmod_h`) under the bolt outline needs a bigger `unmod_h`. |

Coordinates: look at the component side with USB-C on the left. X runs from the PCB's USB edge and Y from the bottom edge, which is the BOOT/GPIO5 side.

Variants to watch for: the **SuperMini Plus** has a WS2812 RGB LED on GPIO8 at about (14.2, 14.6), which is outside the bolt and would stay dark, plus a u.FL connector. Some blue-PCB "C3 Mini" boards have the buttons near the long edges. Neither fits without editing the variables.

## Design notes

- **Retention:** the PCB sits on 0.6 mm rails along its long edges and across the antenna end, plus a pad under the USB receptacle. Cable insertion pushes the board against the antenna-end crush ribs, and pulling the cable pulls the PCB edge against the USB end wall. Two pairs of long-side crush ribs (at x = 2.9, between two castellations, and at x = 21.3) hold both ends in Y. The lid lips (1.2 mm) press on the bare 1.15 mm edge margin, where there are only pads and castellations.
- **Lid fit:** an inset lid with 0.15 mm clearance per side. Each lip carries one 7 mm, 45-degree snap bump (0.25 mm, 0.10 mm net interference) that clicks into a groove in the long wall. The bumps sit low on the lips (4.3 mm lever) and on the parts of the lips that are not joined to the baffle: near the USB end on the BOOT side, and near the antenna end on the 5V side. A 0.6 mm fillet at each lip root spreads the bending stress. The groove ceiling overlaps the bump flank by 0.05 mm to pull the lid onto the board, and the groove extends 0.4 mm further down to tolerate a thinner PCB.
- **Light baffle:** a 1.2 mm black collar follows the whole bolt outline under the lid. It reaches down to 1.5 mm above the PCB and steps up over the buttons (to 2.5 mm), the LDO (to 1.95 mm) and the USB shell, keeping 0.5 mm of air above each part and 0.8 mm beside it. The blue LED is inside it and the red LED is 7 mm outside it. No straight line from the red LED reaches the bolt. In the board model, no surface under the bolt is lit directly by the red LED either: the USB shell, BOOT button and LDO shade it. Only light that bounces several times can leak in, so a white or pink PCB may show a faint pink tint in a dark room. The BOOT guide tube is open at the bottom, so a faint red glow can show in the BOOT hole. That is harmless.
- **USB opening:** 13.2 x 7.6 mm. A 7.0 mm overmold has 0.30 mm of room at the top, and the 13.2 mm bridge can sag 0.1-0.3 mm. USB-C plugs within the spec (6.5 mm or less) have about 0.55 mm. If a very thick plug catches, trim the bridge underside or set `plug_clr_h = 0.40`, which makes the case 0.2 mm taller. The outer chamfer runs only along the sides and top of the opening, so the sill under the plug stays square.
- **Pry notch:** 6 x 0.6 mm, so the end wall keeps 1.4 mm there.
- **Antenna end:** plastic only, no metal.
