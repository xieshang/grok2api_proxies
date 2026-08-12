import { apiRequest } from "@/shared/api/client";

export type ProxyPoolNodeDTO = {
  id: string;
  sourceId: string;
  name: string;
  port: number;
  latencyMs: number;
  testLatencyMs?: number;
  testHistory?: number[];
  consecutiveFailures?: number;
  healthy: boolean;
  blacklisted: boolean;
  nodeKey: string;
  exitIp: string;
  lastError?: string;
  lastTestAt?: string;
  createdAt: string;
  updatedAt: string;
};

export type ProxyPoolSourceDTO = {
  id: string;
  name: string;
  urlConfigured: boolean;
  enabled: boolean;
  refreshInterval: number;
  lastSyncError?: string;
  lastSyncedAt?: string;
  createdAt: string;
  updatedAt: string;
};

export type ProxyPoolConfigDTO = {
  basePort: number;
  maxLatencyMs: number;
  concurrency: number;
  exportHost: string;
  exportScheme: string;
  blacklistTtlSeconds: number;
  testIntervalSeconds: number;
  refreshIntervalSeconds: number;
  maxSubscriptionExportNodes: number; // 0 = auto (all healthy non-blacklisted nodes)
};

export type RefreshResultDTO = {
  parsed: number;
  tested: number;
  healthy: number;
  promoted: number;
  skipped: number;
  blacklisted: number;
};

export type TestAllResultDTO = {
  tested: number;
  healthy: number;
  failed: number;
};

export type ProxyPoolJobDTO = {
  id: string;
  type: "test_all" | "test_failed" | "refresh" | string;
  running: boolean;
  startedAt?: string;
  finishedAt?: string | null;
  total: number;
  done: number;
  healthy: number;
  failed: number;
  error?: string;
  concurrency: number;
};

export type ProxyPoolJobsDTO = {
  current: ProxyPoolJobDTO | null;
  items: ProxyPoolJobDTO[];
};

export type JobStartDTO = {
  jobId: string;
  started: boolean;
};

export type NodeTestResultDTO = {
  id: string;
  testLatencyMs: number;
  testHistory?: number[];
  exitIp?: string;
  removed?: boolean;
  healthy: boolean;
  error?: string;
  lastTestAt?: string;
};

export type ProxyPoolBlacklistEntry = {
  key: string;
  reason: string;
  until?: string;
  created: string;
};

export type ProxyPoolBlacklistListDTO = {
  items: ProxyPoolBlacklistEntry[];
  page: number;
  pageSize: number;
  total: number;
};

export function listSources(): Promise<{ items: ProxyPoolSourceDTO[] }> {
  return apiRequest("/api/admin/v1/proxy-pool/sources", {}, (data) => data as { items: ProxyPoolSourceDTO[] });
}

export function createSource(input: { name: string; url: string; enabled: boolean; refreshInterval: number }): Promise<ProxyPoolSourceDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/sources", { method: "POST", body: input }, (data) => data as ProxyPoolSourceDTO);
}

export function updateSource(
  id: string,
  input: { name: string; url: string; enabled: boolean; refreshInterval: number },
): Promise<ProxyPoolSourceDTO> {
  return apiRequest(`/api/admin/v1/proxy-pool/sources/${id}`, { method: "PUT", body: input }, (data) => data as ProxyPoolSourceDTO);
}

export function deleteSource(id: string): Promise<void> {
  return apiRequest(`/api/admin/v1/proxy-pool/sources/${id}`, { method: "DELETE" }, () => undefined);
}

export type ProxyPoolNodeListDTO = {
  items: ProxyPoolNodeDTO[];
  page: number;
  pageSize: number;
  total: number;
  healthyTotal: number;
  unhealthyTotal: number;
  blacklistedTotal: number;
};

export function listNodes(input: { page?: number; pageSize?: number } = {}): Promise<ProxyPoolNodeListDTO> {
  const query = new URLSearchParams({
    page: String(input.page ?? 1),
    pageSize: String(input.pageSize ?? 20),
  });
  return apiRequest(`/api/admin/v1/proxy-pool/nodes?${query}`, {}, (data) => {
    const raw = data as Partial<ProxyPoolNodeListDTO> & { items?: ProxyPoolNodeDTO[] };
    const items = Array.isArray(raw.items) ? raw.items : [];
    return {
      items,
      page: raw.page ?? input.page ?? 1,
      pageSize: raw.pageSize ?? input.pageSize ?? 20,
      total: raw.total ?? items.length,
      healthyTotal: raw.healthyTotal ?? 0,
      unhealthyTotal: raw.unhealthyTotal ?? 0,
      blacklistedTotal: raw.blacklistedTotal ?? 0,
    };
  });
}

export function refreshAll(): Promise<JobStartDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/refresh", { method: "POST" }, (data) => data as JobStartDTO);
}

export function testAllNodes(): Promise<JobStartDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/nodes/test-all", { method: "POST" }, (data) => data as JobStartDTO);
}

export function testFailedNodes(): Promise<JobStartDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/nodes/test-failed", { method: "POST" }, (data) => data as JobStartDTO);
}

export function getJobs(): Promise<ProxyPoolJobsDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/jobs", {}, (data) => data as ProxyPoolJobsDTO);
}

export function getJob(id: string): Promise<ProxyPoolJobDTO> {
  return apiRequest(`/api/admin/v1/proxy-pool/jobs/${encodeURIComponent(id)}`, {}, (data) => data as ProxyPoolJobDTO);
}

export function testNode(id: string): Promise<NodeTestResultDTO> {
  return apiRequest(`/api/admin/v1/proxy-pool/nodes/${id}/test`, { method: "POST" }, (data) => data as NodeTestResultDTO);
}

export function listBlacklist(input: { page?: number; pageSize?: number } = {}): Promise<ProxyPoolBlacklistListDTO> {
  const query = new URLSearchParams({
    page: String(input.page ?? 1),
    pageSize: String(input.pageSize ?? 20),
  });
  return apiRequest(`/api/admin/v1/proxy-pool/blacklist?${query}`, {}, (data) => {
    const raw = data as Partial<ProxyPoolBlacklistListDTO> & { items?: ProxyPoolBlacklistEntry[] };
    const items = Array.isArray(raw.items) ? raw.items : [];
    return {
      items,
      page: raw.page ?? input.page ?? 1,
      pageSize: raw.pageSize ?? input.pageSize ?? 20,
      total: raw.total ?? items.length,
    };
  });
}

export function addBlacklist(key: string, reason: string, durationSeconds: number): Promise<void> {
  return apiRequest("/api/admin/v1/proxy-pool/blacklist", { method: "POST", body: { key, reason, durationSeconds } }, () => undefined);
}

export function removeBlacklist(key: string): Promise<void> {
  return apiRequest(`/api/admin/v1/proxy-pool/blacklist/${encodeURIComponent(key)}`, { method: "DELETE" }, () => undefined);
}

export function clearBlacklist(): Promise<{ deleted: number }> {
  return apiRequest("/api/admin/v1/proxy-pool/blacklist", { method: "DELETE" }, (data) => data as { deleted: number });
}

export function getConfig(): Promise<ProxyPoolConfigDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/config", {}, (data) => data as ProxyPoolConfigDTO);
}

export function updatePoolConfig(input: Partial<ProxyPoolConfigDTO>): Promise<ProxyPoolConfigDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/config", { method: "PUT", body: input }, (data) => data as ProxyPoolConfigDTO);
}
