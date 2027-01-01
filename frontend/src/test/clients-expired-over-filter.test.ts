import dayjs from 'dayjs';
import { describe, expect, it } from 'vitest';

import {
  activeFilterCount,
  apiBuckets,
  emptyFilters,
  EXPIRED_BUCKET,
  EXPIRED_OVER_DAYS,
  expiredOverBoundaryMs,
  resolveExpiryTo,
  type ClientFilters,
} from '@/pages/clients/filters';

// "Expired more than 15 days" is one of the status checkboxes, but the panel API
// has no bucket of that name: the option is a client-side way of saying "expiry
// upper bound = 15 days ago", which the paged endpoint already understands (and
// which excludes unlimited and delayed-start clients because it keeps
// expiry_time > 0).
describe('clients expired-over status option', () => {
  const sweep = (): ClientFilters => ({ ...emptyFilters(), buckets: [EXPIRED_BUCKET] });

  it('is off by default', () => {
    expect(resolveExpiryTo(emptyFilters())).toBeUndefined();
    expect(activeFilterCount(emptyFilters())).toBe(0);
  });

  it('turns the checked option into an expiry upper bound', () => {
    const filters = sweep();
    expect(resolveExpiryTo(filters)).toBe(dayjs().startOf('day').subtract(15, 'day').valueOf());
    expect(activeFilterCount(filters)).toBe(1);
  });

  it('is counted as one filter and never sent as a status bucket', () => {
    const filters = { ...sweep(), buckets: ['active', EXPIRED_BUCKET, 'online'] };
    expect(activeFilterCount(filters)).toBe(1);
    expect(apiBuckets(filters)).toEqual(['active', 'online']);
    expect(apiBuckets(emptyFilters())).toEqual([]);
  });

  it('keeps the boundary stable within a day and exactly a fortnight in the past', () => {
    const first = expiredOverBoundaryMs(EXPIRED_OVER_DAYS);
    expect(expiredOverBoundaryMs(EXPIRED_OVER_DAYS)).toBe(first);
    const ageDays = (Date.now() - first) / (24 * 60 * 60 * 1000);
    expect(ageDays).toBeGreaterThanOrEqual(15);
    expect(ageDays).toBeLessThan(16);
  });

  it('never widens a hand-picked range', () => {
    const boundary = expiredOverBoundaryMs(EXPIRED_OVER_DAYS);
    const withSweep = (expiryTo: number) => ({ ...sweep(), expiryTo });
    expect(resolveExpiryTo(withSweep(boundary - 5 * 24 * 60 * 60 * 1000))).toBe(
      boundary - 5 * 24 * 60 * 60 * 1000,
    );
    expect(resolveExpiryTo(withSweep(boundary + 5 * 24 * 60 * 60 * 1000))).toBe(boundary);
  });

  it('leaves the range untouched when the option is cleared', () => {
    const to = dayjs().endOf('day').valueOf();
    expect(resolveExpiryTo({ ...emptyFilters(), expiryTo: to })).toBe(to);
  });
});
