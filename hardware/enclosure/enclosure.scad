// =============================================================================
// Power Sentinel - 2-colour enclosure for a bare ESP32-C3 Super Mini
// (no header pins soldered, powered only through its USB-C port)
//
//   openscad --backend=manifold -D 'part="base"' -o base.stl enclosure.scad
//   openscad --backend=manifold -D 'part="lid"'  -o lid.stl  enclosure.scad
//   openscad --backend=manifold -D 'part="bolt"' -o bolt.stl enclosure.scad
//
// Three printed parts:
//   base  - tray that holds the board, printed upright on its flat bottom
//   lid   - inset lid with clamp lips, snap bumps, button poke holes and the
//           light baffle, printed TOP FACE DOWN (z=0 = outer top surface)
//   bolt  - lightning-bolt insert that exactly fills the bolt-shaped cut in the
//           lid. Same coordinate frame as lid.stl. Print it in white/natural
//           PLA as a second part of the lid object (it is the LED window).
//
// COORDINATE FRAME (same as the board research data):
//   Look at the board's component side with the USB-C end on the LEFT.
//   X = along the long edge, 0 at the PCB edge at the USB end.
//   Y = across the short edge, 0 at the bottom edge (the GPIO5..GPIO21 /
//       BOOT side); the 5V/GND/3V3/RST side is at Y = pcb_w.
//   Z = up. In this file z = 0 is the underside of the closed enclosure.
// =============================================================================

part = "assembly";   // "base" | "lid" | "bolt" | "assembly" | "board"
                     // preview helpers: "lid_top" (lid+bolt seen from above,
                     // assembled orientation), "lid_under" (lid+bolt as printed)
explode = 0;         // assembly only: lift the lid by this many mm
lid_alpha = 1.0;     // assembly only: lid transparency (preview mode only)
cut_y = -100;        // assembly only: if > -50, cut the model at y = cut_y
                     // (cross-section view, e.g. cut_y=13.63 through the blue LED)
cut_keep_above = false; // assembly cut: keep y > cut_y (true) or y < cut_y (false)

$fa = 4;
$fs = 0.15;
eps = 0.01;

// ----------------------------------------------------------------------------
// BOARD DIMENSIONS (measure your own board with calipers - see README)
// ----------------------------------------------------------------------------
pcb_l        = 22.52;  // PCB length, USB edge -> antenna edge (seen 22.5-22.7)
pcb_w        = 18.00;  // PCB width (seen 17.8-18.1)
pcb_t        = 1.00;   // PCB thickness. NOT published, 0.8-1.2 seen. MEASURE IT:
                       // the lid clamps the board, so this sets the lid height.
usb_w        = 9.00;   // USB-C shell width (Y)
usb_h        = 3.26;   // USB-C shell height above the PCB top (3.12-3.26)
usb_h_max    = 3.50;   // worst-case shell height used for clearances
usb_depth    = 7.35;   // USB-C shell length along X (front to back)
usb_overhang = 1.50;   // how far the shell sticks out past the PCB edge (1.0-2.0)
usb_cy       = 9.00;   // shell centre in Y (centred on the board)
btn_boot     = [8.73, 6.14];   // BOOT (GPIO9) plunger centre, lower button
btn_rst      = [8.73, 11.83];  // RST (EN) plunger centre, upper button
btn_sx       = 3.10;   // button body size along X
btn_sy       = 4.00;   // button body size along Y (tabs add ~0.5 per end)
btn_h        = 2.00;   // button height incl. plunger (1.65-2.0)
btn_tab      = 0.50;   // button metal tabs stick out this far at each Y end
led_blue     = [11.13, 13.63]; // GPIO8 user LED (blue, 0603, long axis along Y)
led_red      = [5.20, 3.00];   // PWR LED (red, 0603, always on)
led_unc      = 0.35;   // LED position uncertainty (radius) used for the bolt
led_cover    = 1.50;   // the bolt reaches at least this far (+ led_unc) from the
                       // blue LED centre in every direction (>= 3 mm wide window)
ldo_box      = [11.0, 2.4, 13.9, 5.2]; // LDO (SOT23-5) footprint [x0, y0, x1, y1]
ldo_h        = 1.45;   // LDO height
chip_c       = [14.8, 10.0]; // ESP32-C3 (QFN32 5x5, rotated 45 deg) centre
chip_h       = 1.00;
xtal_box     = [16.4, 3.05, 18.9, 6.25]; // 3225 crystal footprint
xtal_h       = 0.90;
diode_box    = [0.85, 2.25, 2.55, 3.55]; // SOD323 diode footprint
diode_h      = 1.00;
ant_x0       = 20.3;   // ceramic chip antenna X range (plastic only around it)
ant_x1       = 22.3;
ant_h        = 1.00;
unmod_h      = 1.00;   // assumed height of the small parts NOT modelled here
                       // (0402/0603 passives, ~0.5-0.9): the baffle stays
                       // baffle_gap above this everywhere

// ----------------------------------------------------------------------------
// FIT / PRINT TOLERANCES (Bambu Lab, 0.4 mm nozzle, PLA)
// ----------------------------------------------------------------------------
clr_y        = 0.20;   // gap between the PCB long edges and the walls (each side)
clr_x        = 0.30;   // extra cavity length at the antenna end (board sits
                       // against the USB end wall; crush ribs take up the gap)
crush        = 0.20;   // how far the antenna-end crush ribs stick out (leaves
                       // clr_x - crush = 0.10 free play for a 22.52 board)
crush_y      = 0.20;   // how far the long-side crush ribs stick out
rib_x        = [2.9, 21.3]; // long-side crush rib positions (between the edge
                       // castellations at the USB end, past the last pin)
fit_clr      = 0.15;   // lid-to-base sliding clearance per side
plug_w       = 12.5;   // largest USB-C plug overmold to accept, width
plug_h       = 7.0;    // largest USB-C plug overmold to accept, height
plug_clr_w   = 0.35;   // extra room for the overmold per side, width
plug_clr_h   = 0.30;   // extra room for the overmold per side, height
poke_d       = 1.5;    // button poke-hole diameter (use a 0.8-1.0 mm paperclip)
rst_shift    = 0.20;   // RST hole nudged this far away from the blue LED so the
                       // bolt can fully cover the LED (plunger is 1.5-1.6 dia).
                       // The hole is at poke_rst (echoed), not exactly btn_rst.

// ----------------------------------------------------------------------------
// ENCLOSURE PARAMETERS
// ----------------------------------------------------------------------------
wall        = 2.0;    // side walls (5 perimeters at 0.4)
floor_t     = 1.6;    // base floor
lid_t       = 1.8;    // lid top plate (the bolt goes through all of it)
rail_h      = 0.6;    // board sits this high above the floor (clears USB-leg solder)
rail_w      = 1.2;    // support rails under the PCB long edges
lip_t       = 1.2;    // lid clamp lips (rest on the bare PCB edge margin)
lip_end     = 0.70;   // lips stop this far from each end of the cavity (clear of
                      // the plate's rounded corners)
lip_fil     = 0.6;    // 45 deg fillet where the lips meet the lid underside
bridge_min  = 1.35;   // plastic left above the USB opening
corner_r    = 2.5;    // outer vertical corner radius
edge_ch     = 0.6;    // outer bottom / top chamfer of the base
lid_ch      = 0.4;    // chamfer on the lid's top edge (forms a V seam)
snap_p      = 0.25;   // snap bump protrusion (interference = snap_p - fit_clr = 0.10)
snap_len    = 7.0;    // snap bump length along X
snap_xc     = [7.6, 17.6]; // bump centre X on the [low-Y, high-Y] side: each sits
                      // on a part of the lip that is not fused to the baffle
snap_zc     = 0.7;    // snap bump centre height above the PCB top (low = longer,
                      // softer lever: 4.3 mm from the lip root)
snap_preload = 0.05;  // the bump's 45 deg flank presses this far onto the groove
                      // ceiling -> pulls the lid down onto the PCB (no rattle)
groove_d    = 0.45;   // groove depth measured from the lip face
groove_xtra = 0.40;   // groove extended downward (tolerates a thinner PCB)
collar_w    = 1.2;    // light baffle wall thickness around the bolt
baffle_gap  = 0.5;    // min air gap between baffle/tubes and parts below
keepout_xy  = 0.8;    // baffle keeps this far (XY) from the modelled tall parts
                      // (position uncertainty + air) where it steps up over them
tube_od     = 3.4;    // poke-hole guide tubes (0.95 mm wall = 2 lines)
key_y       = 4.5;    // orientation key (tab on lid, slot in the antenna end wall)
key_w       = 3.0;
key_d       = 0.7;
pry_y       = 13.5;   // pry notch in the antenna end wall (lift the lid here)
pry_w       = 6.0;
pry_d       = 0.6;    // leaves 1.4 mm of the 2.0 mm wall

// Lightning bolt outline (board XY, mm). Built so that:
//  - the blue LED +/- led_unc is covered by >= 1.5 mm of bolt in every
//    direction (the bolt edge is 1.87 mm from the LED centre at its closest),
//  - the upper-left edge passes between the blue LED and the RST poke hole,
//  - it stays >= 2.2 mm from the BOOT hole and 7 mm from the red LED,
//  - convex corners are rounded (tips >= 0.9 mm wide), features >= 1.2 mm.
bolt_pts = [
    [ 6.490, 16.700],   // top-left
    [10.889, 16.700],   // top-right
    [19.789,  7.800],   // right barb
    [14.356,  7.800],   // inner corner
    [17.900,  0.200],   // tip (rounded off by bolt_round)
    [ 7.800, 10.300],   // left barb
    [11.290, 10.300]    // inner corner
];
bolt_round  = 0.45;   // convex corner radius (tips are 2x this wide)
bolt_fillet = 0.30;   // concave corner radius

// ----------------------------------------------------------------------------
// DERIVED
// ----------------------------------------------------------------------------
cav_x0 = 0;                    // USB end wall inner face (PCB edge rests here)
cav_x1 = pcb_l + clr_x;
cav_y0 = -clr_y;
cav_y1 = pcb_w + clr_y;
ox0 = cav_x0 - wall;  ox1 = cav_x1 + wall;
oy0 = cav_y0 - wall;  oy1 = cav_y1 + wall;

z_pcb_bot = floor_t + rail_h;
z_pcb_top = z_pcb_bot + pcb_t;
usb_cz    = z_pcb_top + usb_h / 2;
open_w    = plug_w + 2 * plug_clr_w;
open_h    = plug_h + 2 * plug_clr_h;
open_z0   = usb_cz - open_h / 2;
open_z1   = usb_cz + open_h / 2;
H_need    = max(open_z1 + bridge_min, z_pcb_top + usb_h_max + 1.2 + lid_t);
H         = ceil(H_need / 0.2) * 0.2;   // overall height (multiple of 0.2)
z_lid_bot = H - lid_t;
collar_z0 = z_pcb_top + unmod_h + baffle_gap;   // lowest baffle level
tube_z0   = z_pcb_top + btn_h + baffle_gap;     // poke tubes stop above the buttons
rst_dir   = (btn_rst - led_blue) / norm(btn_rst - led_blue);
poke_rst  = btn_rst + rst_shift * rst_dir;
poke_boot = btn_boot;
// snap groove level: its 45 deg ceiling overlaps the bump flank by snap_preload
groove_z0 = z_pcb_top + snap_zc + 0.15 + snap_p - groove_d - snap_preload;
// parts taller than unmod_h: [x0, y0, x1, y1, height above the PCB top].
// The baffle steps up over each of them (footprint + keepout_xy).
function btn_box(b) = [b[0] - btn_sx / 2, b[1] - btn_sy / 2 - btn_tab,
                       b[0] + btn_sx / 2, b[1] + btn_sy / 2 + btn_tab, btn_h];
tall_parts = [
    btn_box(btn_boot),
    btn_box(btn_rst),
    concat(ldo_box, [ldo_h]),
    [-usb_overhang, usb_cy - usb_w / 2, usb_depth - usb_overhang, usb_cy + usb_w / 2, usb_h_max]
];

echo(str("ENCLOSURE outer = ", ox1 - ox0, " x ", oy1 - oy0, " x ", H, " mm"));
echo(str("USB opening = ", open_w, " x ", open_h, " mm, z ", open_z0, "..", open_z1));
echo(str("PCB top z = ", z_pcb_top, ", lid underside z = ", z_lid_bot,
         ", baffle bottom z = ", collar_z0, " (", tube_z0, " over the buttons)"));
echo(str("Poke holes: BOOT ", poke_boot, ", RST ", poke_rst, ", d = ", poke_d));
// machine-readable values for tools/check_enclosure.py
echo(PARAMS = [["H", H], ["lid_t", lid_t], ["z_pcb_top", z_pcb_top], ["pcb_t", pcb_t],
               ["usb_cy", usb_cy], ["usb_h", usb_h], ["led_blue", led_blue], ["led_red", led_red],
               ["led_unc", led_unc], ["led_cover", led_cover], ["poke_boot", poke_boot],
               ["poke_rst", poke_rst], ["poke_d", poke_d], ["plug_w", plug_w], ["plug_h", plug_h],
               ["baffle_gap", baffle_gap], ["collar_z0", collar_z0], ["tube_z0", tube_z0],
               ["collar_w", collar_w], ["cav", [cav_x0, cav_y0, cav_x1, cav_y1]],
               ["lip_t", lip_t], ["fit_clr", fit_clr], ["open_z", [open_z0, open_z1]], ["lid_ch", lid_ch]]);

// ----------------------------------------------------------------------------
// HELPERS
// ----------------------------------------------------------------------------
module rrect(x0, y0, x1, y1, r) {
    translate([x0 + r, y0 + r]) offset(r = r) square([x1 - x0 - 2 * r, y1 - y0 - 2 * r]);
}
// rounded box with chamfered bottom (cb) and top (ct) edges
module chamfer_box(x0, y0, x1, y1, z0, z1, r, cb, ct) {
    hull() {
        translate([0, 0, z0]) linear_extrude(eps) rrect(x0 + cb, y0 + cb, x1 - cb, y1 - cb, r - cb);
        translate([0, 0, z0 + cb]) linear_extrude(z1 - z0 - cb - ct) rrect(x0, y0, x1, y1, r);
        translate([0, 0, z1 - eps]) linear_extrude(eps) rrect(x0 + ct, y0 + ct, x1 - ct, y1 - ct, r - ct);
    }
}
module bolt_2d() {
    offset(r = bolt_round) offset(r = -bolt_round)
    offset(r = -bolt_fillet) offset(r = bolt_fillet)
        polygon(bolt_pts);
}
// trapezoid snap profile in the (y, z) plane, protruding toward -y from y = 0
module snap_profile(p, zc) {
    polygon([[0.1, zc - p - 0.25], [-p, zc - 0.15], [-p, zc + 0.15], [0.1, zc + p + 0.25]]);
}
// extrude a (y,z) profile along X from x0 to x1
module along_x(x0, x1) {
    translate([x0, 0, 0]) rotate([90, 0, 90]) linear_extrude(x1 - x0) children();
}
// side(0) = low-Y side of the cavity, side(1) = mirrored to the high-Y side
module side(s) {
    if (s == 0) children();
    else translate([0, pcb_w / 2, 0]) mirror([0, 1, 0]) translate([0, -pcb_w / 2, 0]) children();
}
module both_long_sides() {
    side(0) children();
    side(1) children();
}

// ----------------------------------------------------------------------------
// BASE
// ----------------------------------------------------------------------------
module usb_opening() {
    r = 1.0;   // corner radius (overmolds have >= 1 mm rounded corners)
    // through the end wall only
    translate([ox0 - 1, 0, 0]) rotate([90, 0, 90])
        linear_extrude(cav_x0 - ox0 + 1 + eps)
            translate([usb_cy, usb_cz]) offset(r = r) square([open_w - 2 * r, open_h - 2 * r], center = true);
    // small outer chamfer on the sides and top only: the sill below the
    // opening stays square so it does not run into the base's bottom chamfer
    intersection() {
        hull() {
            translate([ox0 - eps, 0, 0]) rotate([90, 0, 90]) linear_extrude(eps)
                translate([usb_cy, usb_cz]) offset(r = r + 0.4) square([open_w - 2 * r, open_h - 2 * r], center = true);
            translate([ox0 + 0.4, 0, 0]) rotate([90, 0, 90]) linear_extrude(eps)
                translate([usb_cy, usb_cz]) offset(r = r) square([open_w - 2 * r, open_h - 2 * r], center = true);
        }
        translate([ox0 - 1, -50, open_z0 + 0.02]) cube([3, 100, 50]);
    }
}

module snap_groove(xc) {
    // in the low-Y wall; lip face is at y = cav_y0 + fit_clr
    z0 = groove_z0;
    translate([0, cav_y0 + fit_clr, 0])
        along_x(xc - snap_len / 2 - 0.6, xc + snap_len / 2 + 0.6)
            hull() {
                for (dz = [0, -groove_xtra])
                    polygon([[0.3, z0 + dz - groove_d - 0.45], [-groove_d, z0 + dz - 0.15],
                             [-groove_d, z0 + dz + 0.0], [0.3, z0 + dz + groove_d + 0.3]]);
            }
}

module base() {
    difference() {
        chamfer_box(ox0, oy0, ox1, oy1, 0, H, corner_r, edge_ch, edge_ch);
        // board cavity
        translate([cav_x0, cav_y0, floor_t]) cube([cav_x1 - cav_x0, cav_y1 - cav_y0, H]);
        // lead-in chamfer on the inner top edge
        hull() {
            translate([cav_x0, cav_y0, H - 0.3]) cube([cav_x1 - cav_x0, cav_y1 - cav_y0, eps]);
            translate([cav_x0 - 0.3, cav_y0 - 0.3, H]) cube([cav_x1 - cav_x0 + 0.6, cav_y1 - cav_y0 + 0.6, eps]);
        }
        usb_opening();
        // orientation key slot and pry notch in the antenna end wall
        translate([cav_x1 - eps, key_y - key_w / 2, z_lid_bot - 0.2]) cube([key_d + eps, key_w, H]);
        translate([cav_x1 - eps, pry_y - pry_w / 2, z_lid_bot - 0.8]) cube([pry_d + eps, pry_w, H]);
        for (s = [0, 1]) side(s) snap_groove(snap_xc[s]);
    }
    // support rails under the PCB long edges
    both_long_sides()
        translate([cav_x0, cav_y0 - eps, floor_t - eps]) cube([cav_x1 - cav_x0, clr_y + rail_w, rail_h + eps]);
    // support across the antenna end (no parts on the board's underside)
    translate([cav_x1 - clr_x - 0.9, cav_y0, floor_t - eps]) cube([clr_x + 0.9 + eps, cav_y1 - cav_y0, rail_h + eps]);
    // pad under the USB receptacle (between its 4 soldered legs) so a cable
    // push cannot flex the board
    translate([1.5, usb_cy - 2.5, floor_t - eps]) cube([3.0, 5.0, rail_h + eps]);
    // crush ribs at the antenna end: take up the length tolerance so the board
    // is held between the USB end wall and these ribs
    for (y = [2.0, pcb_w - 2.0])
        translate([cav_x1 - crush + 0.5, y, z_pcb_bot - eps])
            cylinder(r = 0.5, h = 0.6);
    // crush ribs on the long walls: one pair near the USB end (between two
    // castellations) and one past the last pin, so neither end can swing in Y
    both_long_sides()
        for (x = rib_x)
            translate([x, cav_y0 + crush_y - 0.5, z_pcb_bot - eps]) cylinder(r = 0.5, h = 0.6);
}

// ----------------------------------------------------------------------------
// LID (assembled orientation, then flipped for printing)
// ----------------------------------------------------------------------------
module lid_plate() {
    px0 = cav_x0 + fit_clr; px1 = cav_x1 - fit_clr;
    py0 = cav_y0 + fit_clr; py1 = cav_y1 - fit_clr;
    hull() {
        translate([0, 0, z_lid_bot]) linear_extrude(lid_t - lid_ch) rrect(px0, py0, px1, py1, 0.5);
        translate([0, 0, H - eps]) linear_extrude(eps) rrect(px0 + lid_ch, py0 + lid_ch, px1 - lid_ch, py1 - lid_ch, 0.5);
    }
    // orientation key tab (fits the slot in the antenna end wall)
    translate([px1 - eps, key_y - key_w / 2 + fit_clr, z_lid_bot])
        cube([key_d + eps, key_w - 2 * fit_clr, lid_t]);
}

module lid_lips() {
    lx0 = cav_x0 + lip_end; lx1 = cav_x1 - lip_end;
    for (s = [0, 1]) side(s) {
        xc = snap_xc[s];
        // clamp lip: from the plate down onto the bare PCB margin
        translate([lx0, cav_y0 + fit_clr, z_pcb_top])
            cube([lx1 - lx0, lip_t, z_lid_bot - z_pcb_top + eps]);
        // 45 deg fillet on the inner side of the lip root (lowers the bending
        // stress where the lip meets the plate; prints as a plain slope)
        translate([0, cav_y0 + fit_clr, 0]) along_x(lx0, lx1)
            polygon([[lip_t - eps, z_lid_bot + eps], [lip_t + lip_fil, z_lid_bot + eps],
                     [lip_t - eps, z_lid_bot - lip_fil]]);
        // snap bump on the outer face of the lip
        // (45 deg faces, 45 deg tapered ends; its root is buried 0.1 in the lip)
        translate([0, cav_y0 + fit_clr, 0])
            intersection() {
                along_x(xc - snap_len / 2 - snap_p - 0.2, xc + snap_len / 2 + snap_p + 0.2)
                    snap_profile(snap_p, z_pcb_top + snap_zc);
                linear_extrude(H)
                    polygon([[xc - snap_len / 2 - snap_p - 0.1, 0.1],
                             [xc - snap_len / 2, -snap_p - 0.1],
                             [xc + snap_len / 2, -snap_p - 0.1],
                             [xc + snap_len / 2 + snap_p + 0.1, 0.1]]);
            }
    }
}

module bolt_prism(z0, z1) {
    translate([0, 0, z0]) linear_extrude(z1 - z0) bolt_2d();
}

module baffle_and_tubes() {
    difference() {
        union() {
            // opaque collar around the whole bolt: only light from inside it
            // (the blue GPIO8 LED) reaches the bolt. It hangs down to
            // unmod_h + baffle_gap above the PCB and steps up over each tall
            // part (buttons, LDO, USB shell) so it never touches a component.
            difference() {
                translate([0, 0, collar_z0]) linear_extrude(z_lid_bot - collar_z0 + eps)
                    difference() { offset(r = collar_w) bolt_2d(); bolt_2d(); }
                for (p = tall_parts)
                    translate([0, 0, collar_z0 - 1])
                        linear_extrude(max(1, z_pcb_top + p[4] + baffle_gap - collar_z0 + 1))
                            offset(delta = keepout_xy)
                                translate([p[0], p[1]]) square([p[2] - p[0], p[3] - p[1]]);
            }
            // poke-hole guide tubes above the buttons
            for (p = [poke_boot, poke_rst])
                translate([p[0], p[1], tube_z0]) cylinder(d = tube_od, h = z_lid_bot - tube_z0 + eps);
        }
        bolt_prism(collar_z0 - 1, H + 1);
    }
}

module lid_asm() {
    difference() {
        union() {
            lid_plate();
            lid_lips();
            baffle_and_tubes();
        }
        bolt_prism(z_lid_bot - 1, H + 1);
        for (p = [poke_boot, poke_rst])
            translate([p[0], p[1], 0]) cylinder(d = poke_d, h = H + 1);
    }
}

module bolt_asm() {
    intersection() {
        bolt_prism(z_lid_bot, H);
        lid_plate_envelope();
    }
}
// the bolt must not stick out past the plate; it only spans the plate thickness
module lid_plate_envelope() {
    translate([cav_x0, cav_y0, z_lid_bot]) cube([cav_x1 - cav_x0, cav_y1 - cav_y0, lid_t]);
}

// print orientation: top face down, z = 0 is the outer top surface
module to_print() { translate([0, 0, H]) rotate([180, 0, 0]) children(); }

// ----------------------------------------------------------------------------
// BOARD MODEL (ghost, for previews and clearance checks)
// ----------------------------------------------------------------------------
module bx(b, h) { translate([b[0], b[1], pcb_t]) cube([b[2] - b[0], b[3] - b[1], h]); }
module board() {
    translate([0, 0, z_pcb_bot]) {
        color("#1d2330") cube([pcb_l, pcb_w, pcb_t]);
        // USB-C receptacle (stadium cross-section)
        color("#c8c8c8") hull()
            for (s = [-1, 1])
                translate([-usb_overhang, usb_cy + s * (usb_w / 2 - usb_h / 2), pcb_t + usb_h / 2])
                    rotate([0, 90, 0]) cylinder(d = usb_h, h = usb_depth);
        // shell legs poking through the PCB
        color("#c8c8c8") for (x = [0.5, 5.5], y = [usb_cy - 4.6, usb_cy + 4.6])
            translate([x - 0.3, y - 0.45, -0.5]) cube([0.6, 0.9, 0.5 + eps]);
        // buttons
        for (b = [btn_boot, btn_rst]) {
            color("#e0e0e0") translate([b[0] - btn_sx / 2, b[1] - btn_sy / 2, pcb_t]) cube([btn_sx, btn_sy, 1.5]);
            color("#e0e0e0") translate([b[0] - btn_sx / 2 + 0.6, b[1] - btn_sy / 2 - btn_tab, pcb_t]) cube([btn_sx - 1.2, btn_sy + 2 * btn_tab, 0.3]);
            color("#202020") translate([b[0], b[1], pcb_t]) cylinder(d = 1.6, h = btn_h);
        }
        // LEDs (0603)
        color("red")  translate([led_red[0] - 0.8, led_red[1] - 0.4, pcb_t]) cube([1.6, 0.8, 0.6]);
        color("#2060ff") translate([led_blue[0] - 0.4, led_blue[1] - 0.8, pcb_t]) cube([0.8, 1.6, 0.6]);
        // ESP32-C3 (QFN32 5x5, rotated 45 deg)
        color("#303030") translate([chip_c[0], chip_c[1], pcb_t]) rotate(45) translate([-2.5, -2.5, 0]) cube([5, 5, chip_h]);
        // LDO (SOT23-5), crystal (3225), diode (SOD323)
        color("#303030") bx(ldo_box, ldo_h);
        color("#b0b0b0") bx(xtal_box, xtal_h);
        color("#303030") bx(diode_box, diode_h);
        // ceramic chip antenna
        color("#d8c8a0") translate([ant_x0, usb_cy - 2.75, pcb_t]) cube([ant_x1 - ant_x0, 5.5, ant_h]);
    }
}

// ----------------------------------------------------------------------------
// PART SELECTION
// ----------------------------------------------------------------------------
c_base = "#3a3d42";
c_lid  = "#2a2c30";
c_bolt = "#ffd21f";

if (part == "base") {
    base();
} else if (part == "lid") {
    to_print() lid_asm();
} else if (part == "bolt") {
    to_print() bolt_asm();
} else if (part == "board") {
    board();
} else if (part == "lid_top") {
    color(c_lid) lid_asm();
    color(c_bolt) bolt_asm();
} else if (part == "lid_under") {
    color(c_lid) to_print() lid_asm();
    color(c_bolt) to_print() bolt_asm();
} else { // assembly
    cutaway() color(c_base) base();
    cutaway() board();
    translate([0, 0, explode]) {
        cutaway() color(c_lid, lid_alpha) lid_asm();
        cutaway() color(c_bolt, lid_alpha) bolt_asm();
    }
}
module cutaway() {
    if (cut_y > -50) intersection() {
        children();
        translate([-50, cut_keep_above ? cut_y : -50, -50]) cube([150, 50 + (cut_keep_above ? 0 : cut_y), 150]);
    }
    else children();
}
