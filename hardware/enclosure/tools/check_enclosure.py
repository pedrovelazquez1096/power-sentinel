"""Geometry checks for the Power Sentinel enclosure.

Run from anywhere (needs OpenSCAD and uv):
  uv run --with trimesh --with numpy --with manifold3d --with scipy --with shapely --with networkx --with rtree \
      python3 tools/check_enclosure.py

All dimensions come from enclosure.scad itself (its `PARAMS = [...]` echo line),
so the checks follow any variable you change. If you changed variables on the
command line instead of in the file, pass the same overrides here, e.g.
  ... check_enclosure.py -D pcb_t=1.2 --build
--build re-exports base/lid/bolt with those overrides into a temp dir and checks
those; without it the STLs next to enclosure.scad are checked.
"""
import argparse
import ast
import re
import subprocess
import sys
import tempfile
from pathlib import Path

import numpy as np
import shapely
import trimesh
from shapely.geometry import Point, Polygon, box
from shapely.ops import unary_union

ok_all = True


def report(name, ok, detail):
    global ok_all
    if ok is None:
        tag = "INFO"
    else:
        ok_all &= bool(ok)
        tag = "PASS" if ok else "FAIL"
    print(f"[{tag}] {name}: {detail}")


def openscad(exe, scad, part, out, defs):
    cmd = [exe, "--backend=manifold", "-D", f'part="{part}"']
    for d in defs:
        cmd += ["-D", d]
    cmd += ["-o", str(out), str(scad)]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        sys.exit(f"openscad failed for {part}:\n{r.stderr}")
    return r.stderr + r.stdout


def parse_params(log):
    m = re.search(r"ECHO: PARAMS = (\[.*\])", log)
    if not m:
        sys.exit("no PARAMS echo found in the OpenSCAD output")
    return {k: v for k, v in ast.literal_eval(m.group(1))}


def inter_vol(a, b):
    r = trimesh.boolean.intersection([a, b], engine="manifold")
    return 0.0 if r.is_empty else abs(r.volume)


def section_polys(mesh, z):
    s = mesh.section(plane_origin=[0, 0, z], plane_normal=[0, 0, 1])
    if s is None:
        return Polygon()
    p2 = s.to_2D(to_2D=np.array([[1, 0, 0, 0], [0, 1, 0, 0], [0, 0, 1, -z], [0, 0, 0, 1]], float),
                 check=False)[0]
    return unary_union(list(p2.polygons_full))


def first_hit(mesh, o, d):
    """distance to the first hit along each ray (inf if none)."""
    out = np.full(len(o), np.inf)
    loc, idx, _ = mesh.ray.intersects_location(o, d, multiple_hits=True)
    if len(idx):
        dist = np.linalg.norm(loc - o[idx], axis=1)
        np.minimum.at(out, idx, dist)
    return out


def sample_in(poly, n, rng):
    mnx, mny, mxx, mxy = poly.bounds
    pts = np.empty((0, 2))
    while len(pts) < n:
        q = rng.uniform([mnx, mny], [mxx, mxy], size=(4 * n, 2))
        pts = np.vstack([pts, q[shapely.contains_xy(poly, q[:, 0], q[:, 1])]])
    return pts[:n]


def overhangs(mesh, allowed):
    """area of downward faces steeper than 45 deg (not on the bed), minus allowed regions.
    46 deg is used as the limit so that the 45 deg chamfers/ramps (faceting noise) pass."""
    n = mesh.face_normals
    c = mesh.triangles_center
    a = mesh.area_faces
    sel = (n[:, 2] < -np.cos(np.radians(44))) & (c[:, 2] > 0.05)
    ok_mask = allowed(c) if allowed else np.zeros(len(c), bool)
    bad = sel & ~ok_mask
    return a[sel].sum(), a[bad].sum(), c[bad]


def main():
    ap = argparse.ArgumentParser()
    here = Path(__file__).resolve().parents[1]
    ap.add_argument("--dir", default=str(here), help="folder with enclosure.scad and the STLs")
    ap.add_argument("-D", dest="defs", action="append", default=[], help="OpenSCAD override, e.g. pcb_t=1.2")
    ap.add_argument("--build", action="store_true", help="re-export base/lid/bolt with the overrides first")
    ap.add_argument("--openscad", default="openscad")
    a = ap.parse_args()
    d = Path(a.dir)
    scad = d / "enclosure.scad"
    tmp = Path(tempfile.mkdtemp(prefix="enclosure-check-"))

    log = openscad(a.openscad, scad, "board", tmp / "board.stl", a.defs)
    P = parse_params(log)
    H, LID_T, Z_PCB_TOP = P["H"], P["lid_t"], P["z_pcb_top"]
    LED_BLUE, LED_RED = tuple(P["led_blue"]), tuple(P["led_red"])
    LED_COVER = P["led_cover"] + P["led_unc"]
    POKES = {"BOOT": tuple(P["poke_boot"]), "RST": tuple(P["poke_rst"])}
    POKE_D = P["poke_d"]
    print(f"params: H={H} lid_t={LID_T} PCB top z={Z_PCB_TOP} pcb_t={P['pcb_t']} blue LED={LED_BLUE} "
          f"red LED={LED_RED} pokes={POKES} d={POKE_D} baffle z>={P['collar_z0']}"
          + (f"  overrides={a.defs}" if a.defs else ""))

    src_dir = d
    if a.build:
        for part in ("base", "lid", "bolt"):
            openscad(a.openscad, scad, part, tmp / f"{part}.stl", a.defs)
        src_dir = tmp
    print(f"checking STLs in {src_dir}\n")

    base = trimesh.load_mesh(src_dir / "base.stl")
    lid_p = trimesh.load_mesh(src_dir / "lid.stl")
    bolt_p = trimesh.load_mesh(src_dir / "bolt.stl")
    board = trimesh.load_mesh(tmp / "board.stl")

    # 1. each STL watertight and one body ------------------------------------
    for name, m in [("base", base), ("lid", lid_p), ("bolt", bolt_p)]:
        bodies = len(m.split(only_watertight=False))
        report(f"{name}.stl watertight / single body",
               m.is_watertight and m.is_winding_consistent and bodies == 1,
               f"watertight={m.is_watertight}, winding_ok={m.is_winding_consistent}, bodies={bodies}, "
               f"volume={m.volume:.1f} mm3, bbox={np.round(m.extents, 2).tolist()}")

    report("lid/bolt print frame (top face on the plate, bolt = full plate thickness)",
           abs(lid_p.bounds[0][2]) < 1e-6 and abs(bolt_p.bounds[0][2]) < 1e-6
           and abs(bolt_p.bounds[1][2] - LID_T) < 1e-6,
           f"lid z {lid_p.bounds[0][2]:.3f}..{lid_p.bounds[1][2]:.3f}, "
           f"bolt z {bolt_p.bounds[0][2]:.3f}..{bolt_p.bounds[1][2]:.3f}")
    report("base sits on z=0", abs(base.bounds[0][2]) < 1e-6 and abs(base.bounds[1][2] - H) < 1e-6,
           f"base z {base.bounds[0][2]:.3f}..{base.bounds[1][2]:.3f} (H = {H})")

    # print frame -> assembled frame
    T = np.array([[1, 0, 0, 0], [0, -1, 0, 0], [0, 0, -1, H], [0, 0, 0, 1]], float)
    lid = lid_p.copy(); lid.apply_transform(T)
    bolt = bolt_p.copy(); bolt.apply_transform(T)

    # 2. bolt vs lid: no overlap, no gap --------------------------------------
    v = inter_vol(lid, bolt)
    report("bolt/lid overlap volume ~0", v < 1e-3, f"{v:.6f} mm3")
    u = trimesh.boolean.union([lid, bolt], engine="manifold")
    dv = u.volume - (lid.volume + bolt.volume)
    report("union volume = lid + bolt", abs(dv) < 1e-3, f"difference {dv:.6f} mm3")
    zmid = H - LID_T / 2
    sec_lid = section_polys(lid, zmid)
    sec_bolt = section_polys(bolt, zmid)
    sec_u = section_polys(u, zmid)
    holes_u = [Polygon(i) for g in getattr(sec_u, "geoms", [sec_u]) for i in g.interiors]
    hole_area = sum(h.area for h in holes_u)
    poke_area = 2 * np.pi * (POKE_D / 2) ** 2
    report("lid+bolt top plate closed except the 2 poke holes",
           len(holes_u) == 2 and abs(hole_area - poke_area) < 0.1,
           f"holes in union section: {len(holes_u)}, area {hole_area:.3f} mm2 (2 poke holes = {poke_area:.3f}); "
           f"bolt section {sec_bolt.area:.3f} mm2")
    lid_holes = [Polygon(i) for g in getattr(sec_lid, "geoms", [sec_lid]) for i in g.interiors]
    bolt_hole = max(lid_holes, key=lambda p: p.area)
    sd = bolt_hole.symmetric_difference(sec_bolt).area
    report("bolt outline == lid cut outline", sd < 1e-3, f"symmetric difference {sd:.6f} mm2")

    # 3. LEDs vs bolt ----------------------------------------------------------
    blue, red = Point(*LED_BLUE), Point(*LED_RED)
    db = sec_bolt.exterior.distance(blue) if sec_bolt.contains(blue) else -sec_bolt.distance(blue)
    report("blue LED covered by bolt with margin", sec_bolt.contains(blue.buffer(LED_COVER, 64)),
           f"LED centre {LED_BLUE} is {db:.2f} mm inside the bolt edge (need >= {LED_COVER:.2f}) "
           f"-> bolt >= {2*db:.2f} mm wide over the LED")
    dr = sec_bolt.distance(red)
    report("red LED not under bolt", dr > 3, f"red LED centre is {dr:.2f} mm outside the bolt outline")
    z_coll = H - LID_T - 0.5
    sec_coll = section_polys(lid, z_coll)
    ring = sec_bolt.buffer(P["collar_w"] - 0.05).difference(sec_bolt.buffer(0.05))
    cov = sec_coll.intersection(ring).area / ring.area
    report("baffle surrounds the whole bolt (just under the plate)", cov > 0.97,
           f"collar covers {cov*100:.1f}% of a ring around the bolt (rest = RST poke-hole bore)")
    baffle_fp = sec_coll.intersection(sec_bolt.buffer(P["collar_w"] + 0.05))   # collar only (not lips/tubes)
    dred = baffle_fp.distance(red)
    report("red LED outside the baffle", not baffle_fp.contains(red) and dred > 1.0,
           f"red LED centre {dred:.2f} mm from the baffle footprint")
    for nm, p in POKES.items():
        dd = sec_bolt.distance(Point(*p)) - POKE_D / 2
        report(f"{nm} poke hole clear of bolt", dd >= 0.5, f"lid web between hole and bolt {dd:.2f} mm")

    # baffle height above the PCB all round the bolt (stepped collar)
    rng = np.random.default_rng(0)
    rp = sample_in(sec_bolt.buffer(P["collar_w"] - 0.15).difference(sec_bolt.buffer(0.15)), 3000, rng)
    o = np.column_stack([rp, np.full(len(rp), Z_PCB_TOP + 1e-3)])
    gap = first_hit(lid, o, np.tile([0, 0, 1.0], (len(o), 1)))
    lo = P["collar_z0"] - Z_PCB_TOP
    report("baffle bottom height above the PCB (around the bolt)", None,
           f"{(np.abs(gap - lo) < 0.02).mean()*100:.0f}% at {lo:.2f} mm, "
           f"{(gap > lo + 0.02).mean()*100:.0f}% stepped up over tall parts (max {gap[np.isfinite(gap)].max():.2f} mm)")

    # line of sight: red LED top -> bolt underside, blocked by the lid alone?
    n = 4000
    src = np.column_stack([rng.uniform(LED_RED[0] - 1.2, LED_RED[0] + 1.2, n),
                           rng.uniform(LED_RED[1] - 0.8, LED_RED[1] + 0.8, n),
                           np.full(n, Z_PCB_TOP + 0.6)])
    tgt = np.column_stack([sample_in(sec_bolt, n, rng), np.full(n, H - LID_T - 0.02)])
    dirs = tgt - src
    dist = np.linalg.norm(dirs, axis=1)
    dirs /= dist[:, None]
    blocked = first_hit(lid, src, dirs) < dist - 1e-3
    report("no straight path from the red LED to the bolt (lid only)", blocked.all(),
           f"{blocked.sum()}/{n} random LED->bolt-underside rays blocked by the lid/baffle")

    # single bounce: red LED -> PCB / part surface under the bolt -> bolt underside
    led_src = np.array([LED_RED[0], LED_RED[1], Z_PCB_TOP + 0.61])
    pts, fi = trimesh.sample.sample_surface_even(board, 40000, seed=2)
    nrm = board.face_normals[fi]
    inside = shapely.contains_xy(sec_bolt, pts[:, 0], pts[:, 1]) & (pts[:, 2] > Z_PCB_TOP - 1e-3)
    pts, nrm = pts[inside] + nrm[inside] * 1e-3, nrm[inside]
    up = np.tile([0, 0, 1.0], (len(pts), 1))
    seen = ~np.isfinite(first_hit(board, pts, up)) & (first_hit(lid, pts, up) > H - LID_T - pts[:, 2] - 1e-3)
    dd = pts - led_src
    ds = np.linalg.norm(dd, axis=1)
    dd /= ds[:, None]
    oo = np.tile(led_src, (len(pts), 1))
    facing = (-(dd * nrm).sum(1)) > 0
    # ignore hits on the LED's own body (first 1.2 mm)
    loc, idx, _ = board.ray.intersects_location(oo, dd, multiple_hits=True)
    hd = np.linalg.norm(loc - oo[idx], axis=1)
    blk_board = np.zeros(len(pts), bool)
    blk_board[idx[(hd > 1.2) & (hd < ds[idx] - 2e-3)]] = True
    blk_lid = first_hit(lid, oo, dd) < ds - 2e-3
    cand = seen & facing
    lit_all = cand & ~blk_board & ~blk_lid
    lit_lidonly = cand & ~blk_lid
    report("single-bounce red light: board surfaces under the bolt lit directly by the red LED",
           lit_all.sum() <= 0.01 * max(cand.sum(), 1),
           f"{lit_all.sum()} of {cand.sum()} sampled surface points that face the LED and are seen by the "
           f"bolt are lit (board model + baffle as occluders); ignoring the board's own parts it would be "
           f"{lit_lidonly.sum()} - the LED is shadowed by the USB shell, BOOT button and LDO")

    # 4. board vs base / lid -----------------------------------------------------
    vb = inter_vol(board, base)
    vl = inter_vol(board, lid)
    report("board model vs base", vb < 1e-3, f"intersection {vb:.6f} mm3")
    report("board model vs lid", vl < 1e-3, f"intersection {vl:.6f} mm3 (lips touch the PCB top by design)")
    cav = P["cav"]
    lip_in = P["fit_clr"] + P["lip_t"] + 0.6 + 0.05   # skip the lips and their root fillets
    inner = trimesh.creation.box(bounds=[[-3, cav[1] + lip_in, 0], [cav[2] + 1, cav[3] - lip_in, H - LID_T + 1e-3]])
    lid_inner = trimesh.boolean.intersection([lid, inner], engine="manifold")
    board_up = board.copy()
    board_up.apply_translation([0, 0, P["baffle_gap"] - 0.01])
    vg = inter_vol(board_up, lid_inner)
    report(f"baffle/tubes >= {P['baffle_gap']} mm above the board parts", vg < 1e-3,
           f"lid (minus lips) vs board raised {P['baffle_gap'] - 0.01:.2f} mm: {vg:.6f} mm3; "
           f"lowest baffle z = {lid_inner.bounds[0][2]:.2f} (PCB top {Z_PCB_TOP}), lid underside z = {H - LID_T:.2f}")
    vlb = inter_vol(lid, base)
    report("lid vs base (only the snap bumps should press on the groove ceiling)", vlb < 0.5,
           f"intersection {vlb:.4f} mm3")

    # 5. USB-C plug overmold fits for shell overhang 1.0..2.0, centre +/-0.2, PCB +/-0.2
    worst = 0.0
    for oh in (1.0, 1.5, 2.0):
        for dy in (-0.2, 0.0, 0.2):
            for dt in (-0.2, 0.0, 0.2):
                cz = Z_PCB_TOP + dt + P["usb_h"] / 2
                prof = box(-P["plug_w"] / 2 + 1, -P["plug_h"] / 2 + 1, P["plug_w"] / 2 - 1,
                           P["plug_h"] / 2 - 1).buffer(1.0, 32)
                plug = trimesh.creation.extrude_polygon(prof, 15)
                M = np.array([[0, 0, 1, -oh - 15], [1, 0, 0, P["usb_cy"] + dy], [0, 1, 0, cz], [0, 0, 0, 1]], float)
                plug.apply_transform(M)
                worst = max(worst, inter_vol(plug, base))
    report(f"{P['plug_w']} x {P['plug_h']} plug overmold (r1.0 corners) reaches the receptacle", worst < 1e-3,
           f"max overmold/base intersection {worst:.6f} mm3 over 27 cases "
           f"(overhang 1.0/1.5/2.0, centre Y +/-0.2, PCB thickness +/-0.2)")

    # 6. no supports needed (print orientation: base upright, lid/bolt top face down)
    oz0, oz1 = P["open_z"]

    def usb_bridge(c):  # the bridge over the USB opening and its corner arcs
        return (c[:, 0] < cav[0] + 0.01) & (c[:, 2] > oz1 - 1.05) & (c[:, 2] < oz1 + 0.01)
    def lid_top_chamfer(c):  # 0.4 mm chamfer on the first two layers (rounded-corner facets)
        return c[:, 2] < P["lid_ch"] + 0.01
    for name, m, allow in [("base", base, usb_bridge), ("lid", lid_p, lid_top_chamfer), ("bolt", bolt_p, None)]:
        tot, bad, where = overhangs(m, allow)
        report(f"{name}: no overhang steeper than 45 deg needing support", bad < 0.05,
               f"steep down-facing area {tot:.2f} mm2 (USB bridge / lid top chamfer), anything else {bad:.3f} mm2"
               + (f" at z {where[:, 2].min():.2f}..{where[:, 2].max():.2f}" if len(where) else ""))

    print("\nOVERALL:", "PASS" if ok_all else "FAIL")
    sys.exit(0 if ok_all else 1)


if __name__ == "__main__":
    main()
