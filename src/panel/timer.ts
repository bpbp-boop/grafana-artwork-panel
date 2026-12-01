export interface TimerScheduler {
  now(): number;
  setTimeout(callback: () => void, delay: number): unknown;
  clearTimeout(handle: unknown): void;
}

const browserScheduler: TimerScheduler = {
  now: () => Date.now(),
  setTimeout: (callback, delay) => globalThis.setTimeout(callback, delay),
  clearTimeout: (handle) => globalThis.clearTimeout(handle as number),
};

/** One-shot timer whose deadline survives React renders and dashboard refreshes. */
export class AbsoluteDeadlineTimer {
  private deadline?: number;
  private handle?: unknown;
  private running = false;
  private callback?: (deadline: number) => void;

  constructor(private readonly scheduler: TimerScheduler = browserScheduler) {}

  start(deadline: number, callback: (deadline: number) => void): void {
    this.stop();
    this.deadline = deadline;
    this.callback = callback;
    this.running = true;
    this.arm();
  }

  startAfter(durationMs: number, callback: (deadline: number) => void): number {
    const deadline = this.scheduler.now() + Math.max(0, durationMs);
    this.start(deadline, callback);
    return deadline;
  }

  /** Change duration without restarting an already elapsed deadline unexpectedly. */
  reschedule(durationMs: number, preserveElapsed = true): number {
    const now = this.scheduler.now();
    const previous = this.deadline ?? now;
    const elapsed = Math.max(0, now - (previous - durationMs));
    const deadline = preserveElapsed && this.running && previous > now ? previous : now + Math.max(0, durationMs - elapsed);
    this.deadline = deadline;
    if (this.running) {this.arm();}
    return deadline;
  }

  /** Called after visibility changes; emits at most one missed deadline. */
  resume(now = this.scheduler.now()): void {
    if (!this.running || this.deadline === undefined || now < this.deadline) {
      if (this.running) {this.arm();}
      return;
    }
    const deadline = this.deadline;
    this.deadline = undefined;
    this.clearHandle();
    this.callback?.(deadline);
  }

  stop(): void {
    this.running = false;
    this.clearHandle();
    this.deadline = undefined;
    this.callback = undefined;
  }

  getDeadline(): number | undefined {
    return this.deadline;
  }

  private clearHandle(): void {
    if (this.handle !== undefined) {this.scheduler.clearTimeout(this.handle);}
    this.handle = undefined;
  }

  private arm(): void {
    this.clearHandle();
    if (!this.running || this.deadline === undefined) {return;}
    const deadline = this.deadline;
    const delay = Math.max(0, deadline - this.scheduler.now());
    this.handle = this.scheduler.setTimeout(() => {
      if (!this.running || this.deadline !== deadline) {return;}
      this.deadline = undefined;
      this.handle = undefined;
      this.callback?.(deadline);
    }, delay);
  }
}
