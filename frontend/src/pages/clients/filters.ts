import dayjs from 'dayjs';

// One-click preset for the expired-customer cleanup: clients whose deadline is
// at least this many calendar days in the past. The paged endpoint already
// filters on an expiry upper bound and keeps `expiry_time > 0`, so unlimited
// (0) and delayed-start (negative) clients drop out on their own — the preset
// only has to turn the day count into that bound.
export const EXPIRED_OVER_DAYS = 15;

export interface ClientFilters {
  buckets: string[];
  protocols: string[];
  inboundIds: number[];
  // Node ids to filter by; 0 is the "local panel" sentinel (inbounds with
  // no nodeId). Mapped onto inbound ids client-side — see ClientsPage.
  nodeIds: number[];
  groups: string[];
  expiryFrom?: number;
  expiryTo?: number;
  // Set to EXPIRED_OVER_DAYS by the filter drawer checkbox; resolved onto
  // expiryTo at query time instead of being stored as a date, so the saved
  // filter keeps meaning "15 days ago" tomorrow rather than a frozen date.
  expiredOverDays?: number;
  usageFromGB?: number;
  usageToGB?: number;
  autoRenew: '' | 'on' | 'off';
  hasTgId: '' | 'yes' | 'no';
  hasComment: '' | 'yes' | 'no';
}

export function emptyFilters(): ClientFilters {
  return {
    buckets: [],
    protocols: [],
    inboundIds: [],
    nodeIds: [],
    groups: [],
    autoRenew: '',
    hasTgId: '',
    hasComment: '',
  };
}

// Midnight, `days` days back — stable for the whole day so the query key does
// not move on every poll.
export function expiredOverBoundaryMs(days: number): number {
  return dayjs().startOf('day').subtract(days, 'day').valueOf();
}

// The effective expiry upper bound: the preset and a hand-picked range both cap
// the deadline, and combining them must not widen the result set.
export function resolveExpiryTo(f: ClientFilters): number | undefined {
  const bounds: number[] = [];
  if (f.expiryTo && f.expiryTo > 0) bounds.push(f.expiryTo);
  if (f.expiredOverDays && f.expiredOverDays > 0) {
    bounds.push(expiredOverBoundaryMs(f.expiredOverDays));
  }
  return bounds.length ? Math.min(...bounds) : undefined;
}

export function activeFilterCount(f: ClientFilters): number {
  let n = 0;
  if (f.buckets.length) n++;
  if (f.protocols.length) n++;
  if (f.inboundIds.length) n++;
  if (f.nodeIds.length) n++;
  if (f.groups.length) n++;
  if (f.expiryFrom || f.expiryTo) n++;
  if (f.expiredOverDays) n++;
  if (f.usageFromGB || f.usageToGB) n++;
  if (f.autoRenew) n++;
  if (f.hasTgId) n++;
  if (f.hasComment) n++;
  return n;
}
