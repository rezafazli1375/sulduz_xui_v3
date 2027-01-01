import dayjs from 'dayjs';

// Day count behind the expired-customer status option: clients whose deadline is
// at least this many calendar days in the past. The paged endpoint already
// filters on an expiry upper bound and keeps `expiry_time > 0`, so unlimited
// (0) and delayed-start (negative) clients drop out on their own — the option
// only has to turn the day count into that bound.
export const EXPIRED_OVER_DAYS = 15;

// Carried inside `buckets` so it is listed, counted, chipped and cleared exactly
// like the other status choices. It never reaches the API: ClientsPage strips it
// from the `filter` parameter (see apiBuckets) and resolves it onto expiryTo.
export const EXPIRED_BUCKET = 'expiredOverDays';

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

// Status buckets the panel API understands, i.e. everything except the local
// expiry sweep, which has no server-side meaning.
export function apiBuckets(f: ClientFilters): string[] {
  return f.buckets.filter((b) => b !== EXPIRED_BUCKET);
}

// The effective expiry upper bound: the sweep and a hand-picked range both cap
// the deadline, and combining them must not widen the result set. The boundary is
// recomputed per query, so a saved filter still means "15 days ago" tomorrow.
export function resolveExpiryTo(f: ClientFilters): number | undefined {
  const bounds: number[] = [];
  if (f.expiryTo && f.expiryTo > 0) bounds.push(f.expiryTo);
  if (f.buckets.includes(EXPIRED_BUCKET)) bounds.push(expiredOverBoundaryMs(EXPIRED_OVER_DAYS));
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
  if (f.usageFromGB || f.usageToGB) n++;
  if (f.autoRenew) n++;
  if (f.hasTgId) n++;
  if (f.hasComment) n++;
  return n;
}
