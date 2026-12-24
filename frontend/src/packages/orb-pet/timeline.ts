import { states, type PetAction, type PetMode, type PetShape, type PetState } from './catalog';
import type { Frame } from './renderer';

const FOOTER: PetState[] = ['curious', 'bored', 'happy', 'playful'];
const HERO: PetState[] = ['waking', 'idle', 'happy', 'idle', 'curious'];
const STILL_EYES = new Set(['sleeping', 'peeking', 'powering-down']);
// 笑眼本身是闭合的，打招呼时移走指针也要保留弧度，避免自动眨眼压平笑脸。
const OWN_BLINK = new Set(['waking', 'drowsy', 'spawning', 'humming', 'happy', 'laughing']);
const GREETING_SECONDS = 1.85;
const FALL_ASLEEP_SECONDS = 2.5;
const DROWSY_AFTER = 80;
const CURIOUS_COOLDOWN = 9;
const GAZE_HOLD_SECONDS = 2.4;
const GAZE_RELEASE_SECONDS = 0.32;

function random(min: number, max: number): number {
  return min + Math.random() * (max - min);
}

function clamp(value: number): number {
  return Number.isFinite(value) ? Math.max(-1, Math.min(1, value)) : 0;
}

function ease(t: number): number {
  return t * t * (3 - 2 * t);
}

// 快闭、短暂停留，睁开稍慢。
function blinkAt(seconds: number): number {
  if (seconds < 0 || seconds >= 0.19) {
    return 0;
  }
  if (seconds < 0.065) {
    return ease(seconds / 0.065);
  }
  return ease(Math.min(1, (0.19 - seconds) / 0.1));
}

function jumpAt(seconds: number): number {
  if (seconds < 0.08 || seconds >= 0.79) {
    return 0;
  }
  const rebound = seconds >= 0.58;
  const t = rebound ? (seconds - 0.58) / 0.21 : (seconds - 0.08) / 0.5;
  return Math.max(0, 4 * t * (1 - t) * (rebound ? 0.16 : 1));
}

/** 时间单位为秒。外部仅在可见且允许动画时推进时钟。 */
export class Timeline {
  public mode: PetMode = 'footer';
  public step = 1;

  private time = 0;
  private baseState: PetState = 'idle';
  private age = 0;
  private duration = random(5, 8);
  private lastVisit?: PetState;
  private heroIndex = 0;
  private lastInteraction = 0;
  private lastMove = -Infinity;
  private nearby = false;
  private noticed = false;
  private curiousAfter = 0;

  private greetingStart = -Infinity;
  private bounceStart = -Infinity;
  private spinStart = -Infinity;
  private burstStart = -Infinity;
  private blinkStart = -Infinity;
  private nextBlink = random(1.6, 4.1);
  private doubleBlink = false;

  private gazeX = 0;
  private gazeY = 0;
  private pointer?: { x: number; y: number };
  private releaseAt = Infinity;
  private glanceX = 0;
  private glanceY = 0;
  private nextGlance = random(1, 2.8);
  private glanceEnd = 0;

  constructor(private readonly autoSleep = true) {}

  private get greetingEnd(): number {
    return this.greetingStart + GREETING_SECONDS;
  }

  public get state(): PetState {
    return this.time < this.greetingEnd ? 'happy' : this.baseState;
  }

  // 手动入睡只播放一次。业务单独指定的“犯困”没有结束时间，仍然保留原来的循环。
  public get fallingAsleep(): boolean {
    return this.mode === 'manual' && this.baseState === 'drowsy' && this.duration !== Infinity;
  }

  public fallAsleep(): void {
    this.select('manual', 'drowsy');
    this.clearGaze(true);
    this.duration = FALL_ASLEEP_SECONDS;
  }

  /** 静态画面保留业务状态，关闭伴随动作和随机表情。 */
  public displayState(reduced: boolean): PetState {
    if (!reduced) return this.state;
    if (this.fallingAsleep) return 'sleeping';
    return this.mode === 'manual' ? this.baseState : 'idle';
  }

  public select(mode: PetMode, state = this.baseState): void {
    this.mode = mode;
    this.step = 1;
    this.heroIndex = 0;
    this.lastVisit = undefined;
    this.lastInteraction = this.time;
    this.curiousAfter = this.time;
    this.noticed = false;
    this.greetingStart = this.bounceStart = this.spinStart = this.burstStart = -Infinity;
    this.blinkStart = -Infinity;
    this.nextBlink = this.time + random(1.6, 4.1);
    this.doubleBlink = false;
    this.age = 0;
    if (mode === 'manual') {
      this.enter(state, Infinity);
    } else if (mode === 'all') {
      this.enter(states[0].id, 3.8);
    } else if (mode === 'footer') {
      // 手动唤醒也复用原有的睁眼动作，结束后回到日常陪伴。
      if (this.baseState === 'sleeping' || this.baseState === 'peeking') this.interact(false);
      else this.enter('idle', random(5, 8));
    } else {
      this.enter('waking', 2.4);
    }
  }

  private enter(state: PetState, duration: number): void {
    this.baseState = state;
    this.duration = duration;
    if (state === 'curious' && this.mode === 'footer') {
      this.noticed = true;
      this.curiousAfter = this.time + CURIOUS_COOLDOWN;
    }
    this.glanceEnd = 0;
    this.nextGlance = this.time + random(1, 2.8);
    if (STILL_EYES.has(state)) {
      this.clearGaze(true);
      this.gazeX = this.gazeY = 0;
    }
  }

  private advance(): void {
    if (this.mode === 'all') {
      this.step = this.step % states.length + 1;
      this.enter(states[this.step - 1].id, 3.8);
    } else if (this.mode === 'statement') {
      this.enter('idle', Infinity);
    } else if (this.mode === 'hero') {
      this.heroIndex = this.heroIndex % (HERO.length - 1) + 1;
      const next = HERO[this.heroIndex];
      this.enter(next, next === 'idle' ? random(4, 6.5) : 2.8);
    } else if (this.baseState === 'drowsy') {
      this.enter('sleeping', Infinity);
    } else if (this.baseState === 'playful') {
      this.enter('happy', 1.8);
    } else if (this.baseState === 'idle') {
      const choices = FOOTER.filter((id) =>
        id !== this.lastVisit && (id !== 'curious' || this.time >= this.curiousAfter),
      );
      this.lastVisit = choices[Math.floor(Math.random() * choices.length)];
      this.enter(this.lastVisit, random(2.6, 3.6));
    } else {
      this.enter('idle', random(5.5, 10));
    }
  }

  private interact(greet: boolean): void {
    if (this.mode !== 'footer') {
      return;
    }
    this.lastInteraction = this.time;
    const peeking = this.baseState === 'peeking';
    const asleep = peeking || this.baseState === 'sleeping' || this.baseState === 'drowsy';
    if (asleep || (greet && this.baseState === 'waking')) {
      // 双击承接单击的半醒姿态，从左眼已睁开、右眼刚开始睁开的时刻继续。
      this.age = peeking && !greet ? .76 : 0;
      this.nextBlink = this.time + random(3, 5);
      this.enter(greet ? 'idle' : 'waking', greet ? random(5, 8) : 2.1);
    }
  }

  private updateCompanion(): void {
    const quiet = this.time - this.lastInteraction;
    if (this.autoSleep && quiet >= DROWSY_AFTER) {
      if (this.baseState !== 'drowsy' && this.baseState !== 'sleeping') {
        this.age = quiet - DROWSY_AFTER;
        this.enter('drowsy', 5);
      }
      return;
    }
    const settled = this.time - this.lastMove;
    if (this.state === 'idle' && this.nearby && !this.noticed && this.time >= this.curiousAfter
      && settled >= 0.45 && settled < 4 && this.age >= 0.45) {
      this.age = 0;
      this.lastVisit = 'curious';
      this.enter('curious', 2.4);
    }
  }

  private leaveNearby(): void {
    if (this.nearby && this.mode === 'footer' && this.baseState === 'curious') {
      this.duration = Math.min(this.duration, this.age + 0.58);
      this.nextBlink = this.time + 0.32;
    }
    this.nearby = false;
    this.noticed = false;
  }

  public setGaze(x: number, y: number): void {
    x = clamp(x);
    y = clamp(y);
    if (this.releaseAt === Infinity && this.pointer?.x === x && this.pointer.y === y) {
      return;
    }
    this.interact(false);
    this.lastMove = this.time;
    // 指针移动优先于随机待机动作。保留主动问候、正在唤醒和看向指针的歪头表情。
    if (this.mode === 'footer' && this.time >= this.greetingEnd) {
      if (this.baseState !== 'curious' && FOOTER.includes(this.baseState)) {
        this.age = 0;
        this.enter('idle', random(5, 8));
      }
      if (this.baseState === 'idle') {
        this.duration = Math.max(this.duration, this.age + GAZE_HOLD_SECONDS + GAZE_RELEASE_SECONDS);
      }
    }
    const radius = Math.hypot(x, y);
    if (radius < 0.7) {
      this.nearby = true;
    } else if (radius > 0.8) {
      this.leaveNearby();
    }
    this.pointer = { x, y };
    this.releaseAt = Infinity;
    this.glanceEnd = 0;
  }

  public clearGaze(immediate = false): void {
    if (immediate) {
      this.pointer = undefined;
      this.releaseAt = Infinity;
      this.nearby = this.noticed = false;
    } else if (this.pointer && this.releaseAt === Infinity) {
      this.leaveNearby();
      this.releaseAt = this.time + GAZE_RELEASE_SECONDS;
    }
  }

  private blink(): void {
    this.blinkStart = this.time;
    this.nextBlink = this.time + random(2.6, 6.4);
    this.doubleBlink = false;
  }

  public trigger(action: PetAction): void {
    this.interact(action === 'greet');
    switch (action) {
      case 'greet':
        this.noticed = this.nearby;
        this.curiousAfter = this.time + CURIOUS_COOLDOWN;
        this.greetingStart = this.time;
        this.burstStart = this.time + 0.14;
        break;
      case 'blink':
        if (!STILL_EYES.has(this.state)) {
          this.blink();
        }
        break;
      case 'spin':
        this.spinStart = this.time;
        break;
      case 'bounce':
        this.bounceStart = this.time;
        break;
      case 'burst':
        this.burstStart = this.time;
        break;
    }
  }

  private updateEyes(dt: number): void {
    const state = this.state;
    const still = STILL_EYES.has(state);
    // 看一会儿静止的指针，再眨眼回正。下一次移动重新跟随，不必再次进入球体范围。
    if (this.pointer && this.time - this.lastMove >= GAZE_HOLD_SECONDS) {
      this.clearGaze();
    }
    if (this.time >= this.releaseAt) {
      this.clearGaze(true);
      this.nextGlance = this.time + random(1.6, 3.2);
      if (!still && !OWN_BLINK.has(state)) {
        this.blink();
      }
    }
    if (still) {
      this.gazeX = this.gazeY = 0;
      return;
    }
    if (this.time >= this.nextBlink && !OWN_BLINK.has(state)) {
      const repeat = !this.doubleBlink && Math.random() < 0.12;
      this.blink();
      if (repeat) {
        this.doubleBlink = true;
        this.nextBlink = this.time + 0.29;
      }
    }
    const target = this.pointer;
    if (!target && state === 'idle' && this.time >= this.nextGlance) {
      this.glanceX = random(0.23, 0.55) * (Math.random() < 0.5 ? -1 : 1);
      this.glanceY = random(-0.28, 0.19);
      this.glanceEnd = this.time + random(0.45, 1.1);
      this.nextGlance = this.glanceEnd + random(1.7, 4.6);
    }

    const greeting = this.time < this.greetingEnd;
    const glance = state === 'idle' && this.time < this.glanceEnd;
    const x = greeting ? 0 : target?.x ?? (glance ? this.glanceX : 0);
    const y = greeting ? 0 : target?.y ?? (glance ? this.glanceY : 0);
    const speed = target || glance ? 14 : 7;
    const blend = 1 - Math.exp(-speed * dt);
    this.gazeX += (x - this.gazeX) * blend;
    this.gazeY += (y - this.gazeY) * blend;
  }

  public tick(dt: number): void {
    this.time += dt;
    // 打招呼暂时接管表情，结束后接着播放原片段，保留轮播位置。
    this.age += Math.min(dt, Math.max(0, this.time - this.greetingEnd));
    if (this.mode === 'footer') {
      this.updateCompanion();
    }
    while (this.age >= this.duration) {
      this.age -= this.duration;
      this.advance();
    }
    this.updateEyes(dt);
  }

  public frame(shape: PetShape, outline: boolean, reduced: boolean): Frame {
    const age = this.time < this.greetingEnd ? this.time - this.greetingStart : this.age;
    const spin = (this.time - this.spinStart) / 1.05;
    const burst = (this.time - this.burstStart) / 0.96;
    return {
      state: this.displayState(reduced),
      sleepProgress: !reduced && this.fallingAsleep ? this.age / this.duration : undefined,
      shape,
      outline,
      reduced,
      time: reduced ? 0 : this.time,
      age: reduced ? .82 : age,
      gazeX: reduced ? 0 : this.gazeX,
      gazeY: reduced ? 0 : this.gazeY,
      blink: reduced || STILL_EYES.has(this.state) ? 0 : blinkAt(this.time - this.blinkStart),
      bounce: reduced ? 0 : jumpAt(this.time - this.bounceStart),
      spin: !reduced && spin < 1 ? ease(spin) : 0,
      burst: !reduced && burst >= 0 && burst <= 1 ? burst : -1,
    };
  }
}
