import { AbsoluteDeadlineTimer, type TimerScheduler } from '../src/panel/timer';

class FakeScheduler implements TimerScheduler {
  clock = 0;
  private timers: Array<{ at: number; callback: () => void }> = [];
  now = () => this.clock;
  setTimeout = (callback: () => void, delay: number) => {
    const timer = { at: this.clock + delay, callback };
    this.timers.push(timer);
    return timer;
  };
  clearTimeout = (handle: unknown) => {
    this.timers = this.timers.filter((timer) => timer !== handle);
  };
  tick(ms: number) {
    this.clock += ms;
    const due = this.timers.filter((timer) => timer.at <= this.clock);
    this.timers = this.timers.filter((timer) => timer.at > this.clock);
    due.forEach((timer) => timer.callback());
  }
}

describe('AbsoluteDeadlineTimer', () => {
  it('fires at an absolute deadline despite time advancing in one jump', () => {
    const scheduler = new FakeScheduler();
    const timer = new AbsoluteDeadlineTimer(scheduler);
    const fired: number[] = [];
    timer.startAfter(1000, (deadline) => fired.push(deadline));
    scheduler.tick(1000);
    expect(fired).toEqual([1000]);
  });

  it('fires at most once after a hidden/background interval', () => {
    const scheduler = new FakeScheduler();
    const timer = new AbsoluteDeadlineTimer(scheduler);
    let count = 0;
    timer.startAfter(1000, () => { count += 1; });
    scheduler.clock = 10000;
    timer.resume();
    timer.resume();
    expect(count).toBe(1);
  });

  it('can be stopped and restarted without a stale callback', () => {
    const scheduler = new FakeScheduler();
    const timer = new AbsoluteDeadlineTimer(scheduler);
    let old = 0;
    let current = 0;
    timer.startAfter(1000, () => { old += 1; });
    timer.stop();
    timer.startAfter(2000, () => { current += 1; });
    scheduler.tick(1000);
    expect(old).toBe(0);
    scheduler.tick(1000);
    expect(current).toBe(1);
  });
});
