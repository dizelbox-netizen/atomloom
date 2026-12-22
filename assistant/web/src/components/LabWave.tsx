import { useEffect, useRef } from "react";

// The two rigid links pivot at the shoulder and elbow. Solve for the joints
// from each tool's path so the gripper stays attached throughout the stroke.
function arm(svg: SVGSVGElement) {
  const shoulder = svg.querySelector(".lab-shoulder")!;
  const elbow = svg.querySelector(".lab-arm")!;
  const wrist = svg.querySelector(".lab-wrist")!;
  const laser = svg.querySelector(".lab-laser");
  const gear = svg.querySelector(".lab-gear");
  const pinion = svg.querySelector(".lab-pinion");
  const radians = Math.PI / 180;
  const pose = (node: Element, x: number, y: number, angle: number) =>
    node.setAttribute("transform", `translate(${x} ${y}) rotate(${angle / radians})`);
  return (t: number) => {
    let x: number, y: number, angle: number;
    if (laser) {
      const sweep = Math.sin(t * 2.8);
      x = 54 + Math.cos(t * 2.8) * 6;
      y = 24 + sweep * 7;
      const line = 42 + sweep * 11;
      angle = Math.atan2(line - y, 79 - x);
      laser.setAttribute("d", `M${x} ${y}L69 ${line}H91L69 ${line+1.5}Z`);
    } else if (gear) {
      const turn = t * Math.PI / 1.8;
      gear.setAttribute("transform", `rotate(${turn / radians})`);
      pinion?.setAttribute("transform", `rotate(${22.5 - 1.5 * turn / radians})`);
      angle = .45 + .32 * Math.sin(turn * 2);
      x = 77 + 7 * Math.cos(turn) - 16 * Math.cos(angle);
      y = 38 + 7 * Math.sin(turn) - 16 * Math.sin(angle);
    } else if (svg.dataset.tool === "check") {
      const press = Math.max(0, 1 - Math.abs((t % 1.8) / 1.8 - .27) * 4);
      angle = 1.12 + press * .35;
      x = 56 + 7 * press;
      y = 14 + 15 * Math.sin(press * Math.PI / 2);
    } else {
      x = 53 + Math.sin(t * 2.55) * 11;
      y = 25 + Math.cos(t * 5.1) * 9;
      angle = .94 - Math.sin(t * 2.55) * .55;
    }
    const dx = x - 20, dy = y - 48;
    const bend = Math.acos(Math.max(-1, Math.min(1, (dx*dx + dy*dy - 33*33 - 38*38) / (2*33*38))));
    const tilt = Math.atan2(dy, dx) - Math.atan2(38 * Math.sin(bend), 33 + 38 * Math.cos(bend));
    pose(shoulder, 20, 48, tilt);
    pose(elbow, 20 + 33 * Math.cos(tilt), 48 + 33 * Math.sin(tilt), tilt + bend);
    pose(wrist, x, y, angle);
  };
}

// A ribbon of square pixels in perspective. Keep pointer tracking and the
// animation clock outside React so the chat never renders at frame rate.
export default function LabWave({moving, step}: {moving: boolean; step: string}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const pulse = useRef(-Infinity);
  const elapsed = useRef(0);
  useEffect(() => {
    if (step) pulse.current = elapsed.current;
  }, [step]);

  useEffect(() => {
    const el = canvas.current;
    const lab = el?.parentElement;
    if (!el || !lab || typeof ResizeObserver === "undefined") return;
    const ctx = el.getContext("2d");
    if (!ctx) return;
    const reduced = matchMedia("(prefers-reduced-motion: reduce)");
    const machines = Array.from(lab.querySelectorAll<SVGSVGElement>(".lab-bot"), arm);
    let w = 0, h = 0, frame = 0, last = 0, visible = true;
    let cursor = -1, cursorY = 0, strength = 0, pointerX = 0;
    let tint: CanvasGradient;
    // Rasterise the alphabet once instead of laying out hundreds of glyphs per frame.
    const alphabet = "01アイカナタエリソキハクルオ235789";
    const atlas = document.createElement("canvas");
    atlas.width = alphabet.length * 20;
    atlas.height = 22;
    const glyphs = atlas.getContext("2d")!;
    glyphs.font = "bold 17px monospace";
    glyphs.fillStyle = "#43f6a0";
    Array.from(alphabet).forEach((c,i)=>glyphs.fillText(c,i*20,17));
    const draw = () => {
      if (!w || !h) return;
      const t = elapsed.current;
      for (const move of machines) move(t);
      const flash = (t - pulse.current) * .86;
      const cols = Math.min(160, Math.ceil(w / 5));
      ctx.clearRect(0, 0, w, h);
      ctx.fillStyle = tint;
      ctx.globalCompositeOperation = "lighter";
      strength += ((cursor < 0 ? 0 : 1) - strength) * .2;
      if (cursor >= 0) pointerX += (cursor - pointerX) * .28;
      for (let x=3; x<w; x+=12) {
        const speed = 22 + (x * 13 % 39);
        const y = (t * speed + x * 17) % (h+48);
        const glow = Math.max(0,1-Math.abs(pointerX-x/w)*8)*strength;
        for (let i=0; i<7; i++) {
          const py = y-i*10;
          if (py < 0 || py > h+10) continue;
          ctx.globalAlpha = (.42+.4*glow) * (1-i/7) * (1-.6*py/h);
          const char = (x + i*7 + Math.floor(t*3)) % alphabet.length;
          ctx.drawImage(atlas,char*20,0,20,22,x,py-10,9,10);
        }
      }
      for (let col = -4; col < cols + 5; col++) {
        const x = col / cols;
        const twist = x * 10.5 - t * 1.28;
        const crest = Math.sin(twist) * .107 + Math.sin(x * 5.7 + t * .86) * .067;
        const spread = .31 + .23 * Math.cos(twist + 1.7);
        const shear = Math.sin(6.3 * x - t * .52) * 29;
        const bend = Math.sin(t * .65 + x * 4) * .8;
        const lift = strength * Math.exp(-Math.pow((pointerX - x) * 10, 2));
        const beam = Math.max(0, 1 - Math.abs(x - flash) * 8);
        for (let row = 0; row < 12; row++) {
          const z = row / 11 - .5;
          const phase = twist + z * 2.6;
          const fold = Math.sin(phase + bend);
          const px = w * x + z * shear + Math.sin(phase) * 7;
          const py = h * (.78 + crest * .8 + fold * .105 + z * spread
            + Math.cos(phase * 1.6 - t * .45) * .036 + lift * (cursorY - .62) * .7);
          const size = 1.65 + z * 1.3 + (beam + lift) * .9;
          ctx.globalAlpha = Math.min(.85, .2 + z * .23 + .055 * fold + .29 * (beam + lift));
          ctx.fillRect(px, py, size, size);
        }
      }
    };
    const tick = (now: number) => {
      if (now - last >= 32) {
        elapsed.current += last ? Math.min(64, now - last) / 1000 : 0;
        last = now;
        draw();
      }
      frame = requestAnimationFrame(tick);
    };
    const sync = () => {
      cancelAnimationFrame(frame);
      last = 0;
      lab.toggleAttribute("data-offscreen", !visible || document.hidden);
      if (moving && visible && !document.hidden && !reduced.matches) frame = requestAnimationFrame(tick);
    };
    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      w = el.clientWidth;
      h = el.clientHeight;
      el.width = Math.round(w * dpr);
      el.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      tint = ctx.createLinearGradient(0, 0, w, 0);
      ["#35ecbd", "#11cc8c", "#73ffee", "#14d48c", "#59ffd8"].forEach((c, i) => tint.addColorStop(i / 4, c));
      draw();
    };
    const point = (event: PointerEvent) => {
      const rect = el.getBoundingClientRect();
      cursor = (event.clientX - rect.left) / rect.width;
      cursorY = (event.clientY - rect.top) / rect.height;
    };
    const leave = () => { cursor = -1; };
    const size = new ResizeObserver(resize);
    const view = new IntersectionObserver(([entry]) => { visible = entry.isIntersecting; sync(); });
    size.observe(el);
    view.observe(el);
    lab.addEventListener("pointermove", point);
    lab.addEventListener("pointerleave", leave);
    document.addEventListener("visibilitychange", sync);
    reduced.addEventListener("change", sync);
    resize();
    sync();
    return () => {
      cancelAnimationFrame(frame);
      size.disconnect();
      view.disconnect();
      lab.removeEventListener("pointermove", point);
      lab.removeEventListener("pointerleave", leave);
      document.removeEventListener("visibilitychange", sync);
      reduced.removeEventListener("change", sync);
    };
  }, [moving]);

  return <canvas ref={canvas} className="lab-wave" aria-hidden="true"/>;
}
