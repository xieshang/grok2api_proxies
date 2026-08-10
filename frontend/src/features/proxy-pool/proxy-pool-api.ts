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
  type: "test_all" | "refresh" | string;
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

export function listSources(): Promise<{ items: ProxyPoolSourceDTO[] }> {
  return apiRequest("/api/admin/v1/proxy-pool/sources", {}, (data) => data as { items: ProxyPoolSourceDTO[] });
}

export function createSource(input: { name: string; url: string; enabled: boolean; refreshInterval: number }): Promise<ProxyPoolSourceDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/sources", { method: "POST", body: input }, (data) => data as ProxyPoolSourceDTO);
}

export function deleteSource(id: string): Promise<void> {
  return apiRequest(`/api/admin/v1/proxy-pool/sources/${id}`, { method: "DELETE" }, () => undefined);
}

export function listNodes(): Promise<{ items: ProxyPoolNodeDTO[] }> {
  return apiRequest("/api/admin/v1/proxy-pool/nodes", {}, (data) => data as { items: ProxyPoolNodeDTO[] });
}

export function refreshAll(): Promise<JobStartDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/refresh", { method: "POST" }, (data) => data as JobStartDTO);
}

export function testAllNodes(): Promise<JobStartDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/nodes/test-all", { method: "POST" }, (data) => data as JobStartDTO);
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

export function listBlacklist(): Promise<{ items: ProxyPoolBlacklistEntry[] }> {
  return apiRequest("/api/admin/v1/proxy-pool/blacklist", {}, (data) => data as { items: ProxyPoolBlacklistEntry[] });
}

export function addBlacklist(key: string, reason: string, durationSeconds: number): Promise<void> {
  return apiRequest("/api/admin/v1/proxy-pool/blacklist", { method: "POST", body: { key, reason, durationSeconds } }, () => undefined);
}

export function removeBlacklist(key: string): Promise<void> {
  return apiRequest(`/api/admin/v1/proxy-pool/blacklist/${encodeURIComponent(key)}`, { method: "DELETE" }, () => undefined);
}

export function getConfig(): Promise<ProxyPoolConfigDTO> {
  return apiRequest("/api/admin/v1/proxy-pool/config", {}, (data) => data as ProxyPoolConfigDTO);
}
