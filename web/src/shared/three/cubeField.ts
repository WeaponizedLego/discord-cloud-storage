import * as THREE from 'three';

export type FieldMode = 'vortex' | 'wall' | 'field';

export interface CubeFieldOptions {
  accent: string;
  count?: number;
  calm?: boolean;
}

/**
 * The animated cube background. Cubes ease between three layouts (a vortex
 * for sign-in, a rippling wall for server picking, a drifting field for the
 * drive) and pulse outwards on burst().
 */
export class CubeField {
  private readonly renderer: THREE.WebGLRenderer;
  private readonly scene = new THREE.Scene();
  private readonly camera = new THREE.PerspectiveCamera(55, 1, 0.1, 300);
  private readonly mesh: THREE.InstancedMesh;
  private readonly orb: THREE.Mesh;
  private readonly stars: THREE.Points;
  private readonly dummy = new THREE.Object3D();
  private readonly timer = new THREE.Timer();
  private readonly cur: Float32Array;
  private readonly seeds: { rs: number; ph: number; sc: number }[] = [];
  private readonly count: number;
  private readonly calm: boolean;
  private mode: FieldMode = 'vortex';
  private burstLevel = 0;
  private mouse = { x: 0, y: 0 };
  private frame = 0;
  private size = { w: 0, h: 0 };

  constructor(private readonly canvas: HTMLCanvasElement, options: CubeFieldOptions) {
    this.count = options.count ?? 520;
    this.calm = options.calm ?? false;
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true });
    this.renderer.setPixelRatio(Math.min(2, window.devicePixelRatio || 1));
    this.scene.fog = new THREE.FogExp2(0x07070d, 0.03);
    this.camera.position.set(0, 0, 24);

    const accent = new THREE.Color(options.accent);
    this.scene.add(new THREE.HemisphereLight(0xa9a4ff, 0x0b0b14, 1.4));
    const sun = new THREE.DirectionalLight(0xffffff, 1.6);
    sun.position.set(6, 10, 12);
    this.scene.add(sun);
    const p1 = new THREE.PointLight(accent, 260, 0, 2);
    p1.position.set(9, 5, 8);
    const p2 = new THREE.PointLight(0xff3d8b, 220, 0, 2);
    p2.position.set(-9, -6, 6);
    this.scene.add(p1, p2);

    this.mesh = new THREE.InstancedMesh(
      new THREE.BoxGeometry(0.5, 0.5, 0.5),
      new THREE.MeshStandardMaterial({ roughness: 0.35, metalness: 0.25 }),
      this.count,
    );
    const palette = [accent, new THREE.Color(0xff3d8b), new THREE.Color(0x6b5bff), new THREE.Color(0x3dd6ff), new THREE.Color(0x2c2b44)];
    this.cur = new Float32Array(this.count * 3);
    for (let i = 0; i < this.count; i++) {
      const k = i % 20;
      const color = k < 3 ? palette[0] : k < 5 ? palette[1] : k < 8 ? palette[2] : k < 9 ? palette[3] : palette[4];
      if (color) this.mesh.setColorAt(i, color);
      this.seeds.push({ rs: 0.2 + ((i * 7) % 11) / 11, ph: i * 1.7, sc: 0.45 + ((i * 13) % 17) / 20 });
      this.cur[i * 3] = (Math.random() - 0.5) * 80;
      this.cur[i * 3 + 1] = (Math.random() - 0.5) * 50;
      this.cur[i * 3 + 2] = -40;
    }
    if (this.mesh.instanceColor) this.mesh.instanceColor.needsUpdate = true;
    this.scene.add(this.mesh);

    const starGeo = new THREE.BufferGeometry();
    const starPos = new Float32Array(1500 * 3);
    for (let i = 0; i < 1500; i++) {
      starPos[i * 3] = (Math.random() - 0.5) * 140;
      starPos[i * 3 + 1] = (Math.random() - 0.5) * 90;
      starPos[i * 3 + 2] = -Math.random() * 90 + 10;
    }
    starGeo.setAttribute('position', new THREE.BufferAttribute(starPos, 3));
    this.stars = new THREE.Points(starGeo, new THREE.PointsMaterial({ size: 0.09, color: 0x9a99c0, transparent: true, opacity: 0.75 }));
    this.scene.add(this.stars);

    this.orb = new THREE.Mesh(
      new THREE.IcosahedronGeometry(9, 1),
      new THREE.MeshBasicMaterial({ color: accent, wireframe: true, transparent: true, opacity: 0.09 }),
    );
    this.scene.add(this.orb);
    this.loop();
  }

  setMode(mode: FieldMode): void {
    this.mode = mode;
  }

  setPointer(x: number, y: number): void {
    this.mouse = { x, y };
  }

  burst(strength = 1): void {
    this.burstLevel = Math.max(this.burstLevel, strength);
  }

  dispose(): void {
    cancelAnimationFrame(this.frame);
    this.scene.traverse((obj) => {
      if (obj instanceof THREE.Mesh || obj instanceof THREE.Points || obj instanceof THREE.InstancedMesh) {
        obj.geometry.dispose();
        const mat = obj.material as THREE.Material | THREE.Material[];
        (Array.isArray(mat) ? mat : [mat]).forEach((m) => m.dispose());
      }
    });
    this.renderer.dispose();
  }

  private target(i: number, t: number, spd: number, b: number, ox: number): [number, number, number] {
    if (this.mode === 'vortex') {
      const a = i * 2.39996 + t * 0.18 * spd * (1 + (i % 7) * 0.04);
      const rad = (2 + Math.sqrt(i) * 0.42) * b;
      return [ox + Math.cos(a) * rad, Math.sin(i * 0.37 + t * 0.7 * spd) * 0.9 + ((i % 3) - 1) * rad * 0.08, Math.sin(a) * rad - 4];
    }
    if (this.mode === 'wall') {
      const c = i % 28;
      const r = Math.floor(i / 28);
      return [(c - 14) * 1.1 * b, (r - 10) * 1.1 * b, -13 + Math.sin(c * 0.45 + t * 1.3 * spd) * 1.2 + Math.cos(r * 0.5 + t * 0.9 * spd) * 1.2];
    }
    return [(((i * 37.7) % 64) - 32) * b, (((i * 53.3) % 36) - 18) * b, -16 - (i % 13) * 1.8 + Math.sin(t * 0.3 * spd + i) * 0.9];
  }

  private readonly loop = (): void => {
    this.frame = requestAnimationFrame(this.loop);
    const w = this.canvas.clientWidth;
    const h = this.canvas.clientHeight;
    if (!w || !h) return;
    if (w !== this.size.w || h !== this.size.h) {
      this.size = { w, h };
      this.renderer.setSize(w, h, false);
      this.camera.aspect = w / h;
      this.camera.updateProjectionMatrix();
    }
    this.timer.update();
    const t = this.timer.getElapsed();
    const spd = this.calm ? 0.35 : 1;
    this.burstLevel *= 0.94;
    const b = 1 + this.burstLevel * 0.35;
    const ox = w > 1000 && this.mode === 'vortex' ? 8 : 0;
    for (let i = 0; i < this.count; i++) {
      const [x, y, z] = this.target(i, t, spd, b, ox);
      const j = i * 3;
      const cx = (this.cur[j] ?? 0) + (x - (this.cur[j] ?? 0)) * 0.05;
      const cy = (this.cur[j + 1] ?? 0) + (y - (this.cur[j + 1] ?? 0)) * 0.05;
      const cz = (this.cur[j + 2] ?? 0) + (z - (this.cur[j + 2] ?? 0)) * 0.05;
      this.cur[j] = cx;
      this.cur[j + 1] = cy;
      this.cur[j + 2] = cz;
      const s = this.seeds[i];
      if (!s) continue;
      this.dummy.position.set(cx, cy, cz);
      this.dummy.rotation.set(t * s.rs * spd + s.ph, t * s.rs * 0.7 * spd, s.ph);
      this.dummy.scale.setScalar(s.sc * (1 + this.burstLevel * 0.4));
      this.dummy.updateMatrix();
      this.mesh.setMatrixAt(i, this.dummy.matrix);
    }
    this.mesh.instanceMatrix.needsUpdate = true;
    const orbScale = this.mode === 'vortex' ? 1 : this.mode === 'wall' ? 1.7 : 2.4;
    this.orb.scale.setScalar(this.orb.scale.x + (orbScale * b - this.orb.scale.x) * 0.04);
    this.orb.position.x += (ox - this.orb.position.x) * 0.04;
    this.orb.rotation.set(t * 0.035 * spd, t * 0.06 * spd, 0);
    this.stars.rotation.y = t * 0.012 * spd;
    this.camera.position.x += (this.mouse.x * 1.8 - this.camera.position.x) * 0.04;
    this.camera.position.y += (-this.mouse.y * 1.2 - this.camera.position.y) * 0.04;
    this.camera.lookAt(ox * 0.35, 0, -4);
    this.renderer.render(this.scene, this.camera);
  };
}
