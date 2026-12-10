import * as THREE from 'three';
import { BIN_X, CUBE, FLOOR_Y, binFor, cubesFor, cubesLanded, ringPosition, slotFor } from './layout';

export type ShredPhase = 'upload' | 'split' | 'encrypt' | 'store' | 'done';

export interface ShredCard {
  name: string;
  ext: string;
  sizeLabel: string;
  chunks: number;
}

export interface ShredderOptions {
  accent: string;
  onPhase?: (phase: ShredPhase) => void;
  /** Called when a cube lands, with the bin (channel) it landed in. */
  onLand?: (cubeIndex: number, bin: number) => void;
}

type CubeMode = 'burst' | 'ring' | 'fall' | 'landed';

interface Cube {
  mesh: THREE.Mesh<THREE.BoxGeometry, THREE.MeshStandardMaterial>;
  i: number;
  mode: CubeMode;
  v: THREE.Vector3;
  spin: THREE.Vector3;
  target: { bin: number; x: number; y: number };
  hit: boolean;
  sealed: boolean;
}

interface Bin {
  edge: THREE.LineBasicMaterial;
  wall: THREE.MeshStandardMaterial;
  glow: number;
}

const CHANNEL_HEX = ['#C6FF3D', '#FF3D8B', '#3DD6FF', '#FFB13D'];
const DEBRIS = 180;
const T_LAND = 1.1;
const T_EXPLODE = 2.3;
const T_RING = 2.75;
const T_SEAL = 3.0;
const T_DROP = 4.1;

/**
 * The 3D "file explodes into chunks that fall into channel bins" scene.
 * Time drives the drop-in, crack and explosion; real upload progress (via
 * setStored) decides when each chunk may fall into its bin.
 */
export class Shredder {
  private readonly renderer: THREE.WebGLRenderer;
  private readonly scene = new THREE.Scene();
  private readonly camera = new THREE.PerspectiveCamera(48, 1, 0.1, 200);
  private readonly timer = new THREE.Timer();
  private readonly accent: THREE.Color;
  private readonly chan: THREE.Color[];
  private readonly flash = new THREE.PointLight(0xffffff, 0, 0, 2);
  private readonly ring: THREE.Mesh<THREE.RingGeometry, THREE.MeshBasicMaterial>;
  private readonly debris: THREE.InstancedMesh;
  private readonly debrisPos = new Float32Array(DEBRIS * 3);
  private readonly debrisVel = new Float32Array(DEBRIS * 3);
  private readonly dummy = new THREE.Object3D();
  private readonly bins: Bin[] = [];
  private readonly disposables: { dispose(): void }[] = [];
  private file: THREE.Mesh | null = null;
  private fileSide: THREE.MeshStandardMaterial | null = null;
  private cubes: Cube[] = [];
  private debrisAge = 99;
  private shake = 0;
  private t = 0;
  private card: ShredCard | null = null;
  private exploded = false;
  private allowed = 0;
  private nextDropAt = 0;
  private landed = 0;
  private phase: ShredPhase | null = null;
  private frame = 0;
  private size = { w: 0, h: 0 };
  private camZ = 18;
  private slow = false;

  constructor(private readonly canvas: HTMLCanvasElement, private readonly options: ShredderOptions) {
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true });
    this.renderer.setPixelRatio(Math.min(2, window.devicePixelRatio || 1));
    this.accent = new THREE.Color(options.accent);
    this.chan = [this.accent.clone(), new THREE.Color(0xff3d8b), new THREE.Color(0x3dd6ff), new THREE.Color(0xffb13d)];
    this.scene.fog = new THREE.Fog(0x07070d, 18, 42);
    this.scene.add(new THREE.HemisphereLight(0xb7b2ff, 0x0b0b14, 1.3));
    const sun = new THREE.DirectionalLight(0xffffff, 1.4);
    sun.position.set(5, 12, 10);
    this.scene.add(sun);
    this.flash.position.set(0, 2.2, 3);
    this.scene.add(this.flash);

    const floor = new THREE.GridHelper(48, 48, 0x3a3a5a, 0x16162a);
    floor.position.y = FLOOR_Y;
    this.scene.add(floor);
    this.buildBins();

    this.debris = new THREE.InstancedMesh(
      this.own(new THREE.TetrahedronGeometry(0.16)),
      this.own(new THREE.MeshStandardMaterial({ roughness: 0.3, metalness: 0.3, emissive: 0x222222 })),
      DEBRIS,
    );
    const colors = [this.accent, new THREE.Color(0xffffff), new THREE.Color(0xff3d8b), new THREE.Color(0x6b5bff)];
    for (let i = 0; i < DEBRIS; i++) this.debris.setColorAt(i, colors[i % colors.length] ?? this.accent);
    if (this.debris.instanceColor) this.debris.instanceColor.needsUpdate = true;
    this.scene.add(this.debris);

    this.ring = new THREE.Mesh(
      this.own(new THREE.RingGeometry(0.6, 0.8, 72)),
      this.own(new THREE.MeshBasicMaterial({ color: this.accent, transparent: true, opacity: 0, side: THREE.DoubleSide, depthWrite: false })),
    );
    this.scene.add(this.ring);
    this.loop();
  }

  setSlowMotion(slow: boolean): void {
    this.slow = slow;
  }

  /** Starts a new file: drops the card in and resets everything else. */
  start(card: ShredCard): void {
    this.clearRun();
    this.card = card;
    const tex = this.own(this.fileTexture(card));
    this.fileSide = this.own(new THREE.MeshStandardMaterial({ color: 0x1b1b2b, emissive: this.accent, emissiveIntensity: 0.25, roughness: 0.4 }));
    const front = this.own(new THREE.MeshStandardMaterial({ map: tex, emissive: 0xffffff, emissiveMap: tex, emissiveIntensity: 0.55, roughness: 0.5 }));
    const side = this.fileSide;
    this.file = new THREE.Mesh(this.own(new THREE.BoxGeometry(3, 3.75, 0.3)), [side, side, side, side, front, side]);
    this.file.position.set(0, 14, 0);
    this.scene.add(this.file);
    this.setPhase('upload');
  }

  /** Real progress: how many of the file's chunks are stored in Discord. */
  setStored(stored: number): void {
    if (!this.card) return;
    this.allowed = cubesLanded(stored, this.card.chunks);
  }

  dispose(): void {
    cancelAnimationFrame(this.frame);
    this.clearRun();
    this.disposables.forEach((d) => d.dispose());
    this.debris.dispose();
    this.renderer.dispose();
  }

  private own<T extends { dispose(): void }>(thing: T): T {
    this.disposables.push(thing);
    return thing;
  }

  private setPhase(phase: ShredPhase): void {
    if (this.phase === phase) return;
    this.phase = phase;
    this.options.onPhase?.(phase);
  }

  private buildBins(): void {
    BIN_X.forEach((x, i) => {
      const geo = this.own(new THREE.BoxGeometry(3.3, 2.6, 2.6));
      const color = this.chan[i] ?? this.accent;
      const wall = this.own(new THREE.MeshStandardMaterial({ color, transparent: true, opacity: 0.07, side: THREE.DoubleSide, depthWrite: false }));
      const edge = this.own(new THREE.LineBasicMaterial({ color, transparent: true, opacity: 0.55 }));
      const group = new THREE.Group();
      group.add(new THREE.Mesh(geo, wall), new THREE.LineSegments(this.own(new THREE.EdgesGeometry(geo)), edge));
      group.position.set(x, FLOOR_Y + 1.3, 0);
      this.scene.add(group);
      const label = this.label(`#shard-0${i}`, CHANNEL_HEX[i] ?? '#C6FF3D');
      label.position.set(x, FLOOR_Y - 0.83, 1.6);
      this.scene.add(label);
      this.bins.push({ edge, wall, glow: 0 });
    });
  }

  private label(text: string, color: string): THREE.Sprite {
    const c = document.createElement('canvas');
    c.width = 512;
    c.height = 128;
    const g = c.getContext('2d');
    if (g) {
      g.font = '600 56px "JetBrains Mono", monospace';
      g.fillStyle = color;
      g.textAlign = 'center';
      g.textBaseline = 'middle';
      g.fillText(text, 256, 64);
    }
    const sprite = new THREE.Sprite(
      this.own(new THREE.SpriteMaterial({ map: this.own(new THREE.CanvasTexture(c)), transparent: true, depthWrite: false })),
    );
    sprite.scale.set(3.4, 0.85, 1);
    return sprite;
  }

  private fileTexture(card: ShredCard): THREE.CanvasTexture {
    const c = document.createElement('canvas');
    c.width = 480;
    c.height = 600;
    const g = c.getContext('2d');
    const acc = `#${this.accent.getHexString()}`;
    if (g) {
      g.fillStyle = '#0E0E18';
      g.fillRect(0, 0, 480, 600);
      g.strokeStyle = acc;
      g.lineWidth = 14;
      g.strokeRect(7, 7, 466, 586);
      g.textAlign = 'center';
      g.textBaseline = 'middle';
      g.fillStyle = acc;
      g.font = '700 150px "Space Grotesk", sans-serif';
      g.fillText(card.ext || 'FILE', 240, 250, 420);
      g.fillStyle = '#EDEDF5';
      g.font = '500 34px "JetBrains Mono", monospace';
      g.fillText(card.name, 240, 430, 440);
      g.fillStyle = '#8A89A0';
      g.font = '400 30px "JetBrains Mono", monospace';
      g.fillText(`${card.sizeLabel} → ${card.chunks} ${card.chunks === 1 ? 'chunk' : 'chunks'}`, 240, 485, 440);
    }
    return new THREE.CanvasTexture(c);
  }

  private clearRun(): void {
    if (this.file) {
      this.scene.remove(this.file);
      this.file = null;
    }
    this.cubes.forEach((c) => {
      this.scene.remove(c.mesh);
      c.mesh.material.dispose();
    });
    this.cubes = [];
    this.t = 0;
    this.exploded = false;
    this.allowed = 0;
    this.nextDropAt = 0;
    this.landed = 0;
    this.phase = null;
  }

  private explode(): void {
    const file = this.file;
    const card = this.card;
    if (!file || !card) return;
    this.exploded = true;
    file.visible = false;
    this.flash.intensity = 900;
    this.shake = 0.9;
    this.ring.position.copy(file.position);
    this.ring.scale.setScalar(0.1);
    this.ring.material.opacity = 1;
    this.ring.lookAt(this.camera.position);
    this.debrisAge = 0;
    for (let i = 0; i < DEBRIS; i++) {
      const th = Math.random() * Math.PI * 2;
      const ph = Math.acos(Math.random() * 2 - 1);
      const sp = 5 + Math.random() * 11;
      this.debrisPos.set([file.position.x + (Math.random() - 0.5) * 2.6, file.position.y + (Math.random() - 0.5) * 3.2, (Math.random() - 0.5) * 0.4], i * 3);
      this.debrisVel.set([Math.sin(ph) * Math.cos(th) * sp, Math.cos(ph) * sp * 0.8 + 3, Math.sin(ph) * Math.sin(th) * sp * 0.6], i * 3);
    }
    const geo = this.own(new THREE.BoxGeometry(CUBE, CUBE, CUBE));
    const n = cubesFor(card.chunks);
    for (let i = 0; i < n; i++) {
      const mesh = new THREE.Mesh(geo, new THREE.MeshStandardMaterial({ color: 0xffffff, emissive: 0xffffff, emissiveIntensity: 0.9, roughness: 0.3, metalness: 0.2 }));
      mesh.position.copy(file.position);
      mesh.position.x += ((i % 3) - 1) * 0.9;
      mesh.position.y += ((Math.floor(i / 3) % 4) - 1.5) * 0.9;
      const a = (i / n) * Math.PI * 2 + Math.random() * 0.4;
      this.scene.add(mesh);
      this.cubes.push({
        mesh,
        i,
        mode: 'burst',
        v: new THREE.Vector3(Math.cos(a) * (6 + Math.random() * 4), Math.sin(a) * 5 + 4, (Math.random() - 0.5) * 6),
        spin: new THREE.Vector3(Math.random() * 6 - 3, Math.random() * 6 - 3, Math.random() * 6 - 3),
        target: slotFor(i),
        hit: false,
        sealed: false,
      });
    }
  }

  private land(c: Cube): void {
    const color = this.chan[c.target.bin] ?? this.accent;
    c.mesh.material.color.copy(color);
    c.mesh.material.emissive.copy(color);
    c.mesh.material.emissiveIntensity = 0.55;
    const bin = this.bins[c.target.bin];
    if (bin) bin.glow = 1;
    this.shake = Math.max(this.shake, 0.12);
    this.landed += 1;
    this.options.onLand?.(c.i, binFor(c.i));
    if (this.landed >= this.cubes.length) this.setPhase('done');
  }

  private stepFile(now: number): void {
    const f = this.file;
    if (!f || this.exploded) return;
    const t = this.t;
    if (t < T_LAND) {
      const k = Math.min(1, t / T_LAND);
      const e = 1 + 2.70158 * Math.pow(k - 1, 3) + 1.70158 * Math.pow(k - 1, 2);
      f.position.y = 14 + (2.2 - 14) * e;
      f.rotation.y = (1 - e) * Math.PI * 3;
      return;
    }
    this.setPhase('split');
    const k = Math.min(1, (t - T_LAND) / (T_EXPLODE - T_LAND));
    const amp = k * k * 0.22;
    f.position.set((Math.random() - 0.5) * amp, 2.2 + (Math.random() - 0.5) * amp, 0);
    f.rotation.set(0, Math.sin(now * 2) * 0.12, (Math.random() - 0.5) * amp * 0.4);
    f.scale.setScalar(1 + Math.sin(t * 40) * 0.02 * k);
    if (this.fileSide) this.fileSide.emissiveIntensity = 0.25 + k * 2.5;
    if (t >= T_EXPLODE) this.explode();
  }

  private stepCubes(dt: number): void {
    if (!this.exploded) return;
    const t = this.t;
    const n = this.cubes.length;
    if (t > T_RING + 0.15) this.setPhase('encrypt');
    if (t > T_DROP && this.allowed > 0 && this.phase !== 'done') this.setPhase('store');
    const gap = Math.max(0.08, Math.min(0.3, 3 / n));
    for (const c of this.cubes) {
      const m = c.mesh;
      if (c.mode === 'burst') {
        c.v.multiplyScalar(0.9);
        m.position.addScaledVector(c.v, dt);
        if (t > T_RING) c.mode = 'ring';
      } else if (c.mode === 'ring') {
        const p = ringPosition(c.i, n, t);
        m.position.x += (p.x - m.position.x) * 0.1;
        m.position.y += (p.y - m.position.y) * 0.1;
        m.position.z += (p.z - m.position.z) * 0.1;
        if (!c.sealed && t > T_SEAL + (c.i / n) * 0.9) {
          c.sealed = true;
          m.material.color.set(0x6b5bff);
          m.material.emissive.set(0xff3d8b);
          m.material.emissiveIntensity = 2.2;
          m.scale.setScalar(1.45);
        }
        if (c.sealed) {
          m.material.emissiveIntensity += (0.45 - m.material.emissiveIntensity) * 0.06;
          m.scale.setScalar(m.scale.x + (1 - m.scale.x) * 0.12);
        }
        if (t > T_DROP && c.i < this.allowed && t >= this.nextDropAt) {
          c.mode = 'fall';
          c.v.set(0, 2.5, 0);
          this.nextDropAt = t + gap;
        }
      } else if (c.mode === 'fall') {
        const pull = Math.min(1, 7 * dt);
        m.position.x += (c.target.x - m.position.x) * pull;
        m.position.z += (0 - m.position.z) * pull;
        c.v.y -= 30 * dt;
        m.position.y += c.v.y * dt;
        if (m.position.y <= c.target.y) {
          m.position.y = c.target.y;
          if (!c.hit) {
            c.hit = true;
            this.land(c);
          }
          if (Math.abs(c.v.y) > 3) c.v.y = -c.v.y * 0.32;
          else c.mode = 'landed';
        }
      }
      if (c.mode === 'landed') {
        m.rotation.x *= 0.8;
        m.rotation.y *= 0.8;
        m.rotation.z *= 0.8;
        m.position.x += (c.target.x - m.position.x) * 0.3;
      } else {
        m.rotation.x += c.spin.x * dt;
        m.rotation.y += c.spin.y * dt;
        m.rotation.z += c.spin.z * dt;
      }
    }
  }

  private stepDebris(dt: number, now: number): void {
    this.debrisAge += dt;
    const life = Math.max(0, 1 - this.debrisAge / 2.2);
    for (let i = 0; i < DEBRIS; i++) {
      const j = i * 3;
      if (life > 0) {
        this.debrisVel[j + 1] = (this.debrisVel[j + 1] ?? 0) - 16 * dt;
        this.debrisVel[j] = (this.debrisVel[j] ?? 0) * 0.985;
        this.debrisVel[j + 2] = (this.debrisVel[j + 2] ?? 0) * 0.985;
        for (let a = 0; a < 3; a++) this.debrisPos[j + a] = (this.debrisPos[j + a] ?? 0) + (this.debrisVel[j + a] ?? 0) * dt;
        if ((this.debrisPos[j + 1] ?? 0) < FLOOR_Y + 0.1) {
          this.debrisPos[j + 1] = FLOOR_Y + 0.1;
          this.debrisVel[j + 1] = (this.debrisVel[j + 1] ?? 0) * -0.3;
        }
      }
      this.dummy.position.set(this.debrisPos[j] ?? 0, this.debrisPos[j + 1] ?? 0, this.debrisPos[j + 2] ?? 0);
      this.dummy.rotation.set(now * 3 + i, now * 2 + i, 0);
      this.dummy.scale.setScalar(life * (0.6 + (i % 5) * 0.25));
      this.dummy.updateMatrix();
      this.debris.setMatrixAt(i, this.dummy.matrix);
    }
    this.debris.instanceMatrix.needsUpdate = true;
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
      const fit = 19 / (2 * Math.tan((this.camera.fov * Math.PI) / 360) * this.camera.aspect);
      this.camZ = Math.max(17, fit + 1.5);
      this.camera.updateProjectionMatrix();
    }
    this.timer.update();
    const now = this.timer.getElapsed();
    const dt = Math.min(this.timer.getDelta(), 0.05) * (this.slow ? 0.3 : 1);
    if (this.card) {
      this.t += dt;
      this.stepFile(now);
      this.stepCubes(dt);
    }
    this.stepDebris(dt, now);
    if (this.ring.material.opacity > 0) {
      this.ring.scale.setScalar(this.ring.scale.x + dt * 22);
      this.ring.material.opacity = Math.max(0, this.ring.material.opacity - dt * 1.6);
    }
    this.flash.intensity *= Math.pow(0.04, dt);
    for (const b of this.bins) {
      b.glow *= Math.pow(0.05, dt);
      b.edge.opacity = 0.55 + b.glow * 0.45;
      b.wall.opacity = 0.07 + b.glow * 0.25;
    }
    this.shake *= Math.pow(0.02, dt);
    const sx = (Math.random() - 0.5) * this.shake;
    const sy = (Math.random() - 0.5) * this.shake;
    this.camera.position.set(Math.sin(now * 0.25) * 1.6 + sx, 2.6 + sy, this.camZ);
    this.camera.lookAt(0, -0.6, 0);
    this.renderer.render(this.scene, this.camera);
  };
}
