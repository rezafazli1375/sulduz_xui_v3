import dayjs from 'dayjs';
import { describe, expect, it } from 'vitest';

import {
  activeFilterCount,
  emptyFilters,
  EXPIRED_OVER_DAYS,
  expiredOverBoundaryMs,
  resolveExpiryTo,
  type ClientFilters,
} from '@/pages/clients/filters';

// The "expired more than 15 days ago" preset has no backend parameter of its own:
// it is a client-side way of saying "expiry upper bound = 15 days ago", which the
// paged endpoint already understands (and which excludes unlimited and
// delayed-start clients because it keeps expiry_time > 0).
describe('clients expired-over filter', () => {
  it('is off by default', () => {
    expect(resolveExpiryTo(emptyFilters())).toBeUndefined();
    expect(activeFilterCount(emptyFilters())).toBe(0);
  });

  it('turns the day count into an expiry upper bound', () => {
    const filters: ClientFilters = { ...emptyFilters(), expiredOverDays: EXPIRED_OVER_DAYS };
    expect(resolveExpiryTo(filters)).toBe(dayjs().startOf('day').subtract(15, 'day').valueOf());
    expect(activeFilterCount(filters)).toBe(1);
  });

  it('keeps the boundary stable within a day and exactly a fortnight in the past', () => {
    const first = expiredOverBoundaryMs(15);
    expect(expiredOverBoundaryMs(15)).toBe(first);
    const ageDays = (Date.now() - first) / (24 * 60 * 60 * 1000);
    expect(ageDays).toBeGreaterThanOrEqual(15);
    expect(ageDays).toBeLessThan(16);
  });

  it('never widens a hand-picked range', () => {
    const boundary = expiredOverBoundaryMs(EXPIRED_OVER_DAYS);
    const tighter = boundary - 5 * 24 * 60 * 60 * 1000;
    const looser = boundary + 5 * 24 * 60 * 60 * 1000;
    expect(resolveExpiryTo({ ...emptyFilters(), expiryTo: tighter, expiredOverDays: 15 })).toBe(
      tighter,
    );
    expect(resolveExpiryTo({ ...emptyFilters(), expiryTo: looser, expiredOverDays: 15 })).toBe(
      boundary,
    );
  });

  it('leaves the range untouched when the preset is cleared', () => {
    const to = dayjs().endOf('day').valueOf();
    expect(resolveExpiryTo({ ...emptyFilters(), expiryTo: to })).toBe(to);
  });
});
