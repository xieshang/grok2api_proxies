import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Ban, Network, Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
  addBlacklist,
  clearBlacklist,
  createSource,
  deleteSource,
  getConfig,
  getJobs,
  listBlacklist,
  listNodes,
  listSources,
  refreshAll,
  removeBlacklist,
  testAllNodes,
  testFailedNodes,
  testNode,
  updatePoolConfig,
  updateSource,
  type NodeTestResultDTO,
  type ProxyPoolConfigDTO,
  type ProxyPoolJobDTO,
  type ProxyPoolNodeDTO,
  type ProxyPoolSourceDTO,
} from "@/features/proxy-pool/proxy-pool-api";
import { ErrorState } from "@/shared/components/data-state";
import { PageHeader } from "@/shared/components/page-header";
import { Pagination } from "@/shared/components/pagination";

function formatTestHistory(history?: number[] | null, fallbackMs?: number): string {
  const items = Array.isArray(history) ? history.filter((v) => typeof v === "number") : [];
  if (items.length === 0) {
    return (fallbackMs ?? 0) > 0 ? `${fallbackMs}ms` : "-";
  }
  return items.map((v) => (v < 0 ? "-" : String(v))).join("/");
}

type JobProgress = {
  running: boolean;
  type: string;
  total: number;
  done: number;
  healthy: number;
  failed: number;
  concurrency: number;
  error?: string;
  jobId?: string;
};

const idleProgress: JobProgress = {
  running: false,
  type: "",
  total: 0,
  done: 0,
  healthy: 0,
  failed: 0,
  concurrency: 0,
};

function jobToProgress(job: ProxyPoolJobDTO | null | undefined): JobProgress {
  if (!job) {
    return idleProgress;
  }
  return {
    running: Boolean(job.running),
    type: job.type || "",
    total: job.total || 0,
    done: job.done || 0,
    healthy: job.healthy || 0,
    failed: job.failed || 0,
    concurrency: job.concurrency || 0,
    error: job.error || "",
    jobId: job.id,
  };
}

export function ProxyPoolPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [sourceOpen, setSourceOpen] = useState(false);
  const [editingSourceId, setEditingSourceId] = useState<string | null>(null);
  const [sourceForm, setSourceForm] = useState({ name: "", url: "", enabled: true, refreshInterval: 3600 });
  const [configOpen, setConfigOpen] = useState(false);
const [configForm, setConfigForm] = useState<ProxyPoolConfigDTO>({
  basePort: 24000,
  maxLatencyMs: 3000,
  concurrency: 16,
  exportHost: "127.0.0.1",
  exportScheme: "http",
  blacklistTtlSeconds: 86400,
  testIntervalSeconds: 300,
  refreshIntervalSeconds: 3600,
  maxSubscriptionExportNodes: 0, // 0 = auto (all healthy non-blacklisted nodes)
});
  const [blacklistKey, setBlacklistKey] = useState("");
  const [blacklistReason, setBlacklistReason] = useState("manual");
  const [blacklistPage, setBlacklistPage] = useState(1);
  const [blacklistPageSize, setBlacklistPageSize] = useState(20);
  const [nodesPage, setNodesPage] = useState(1);
  const [nodesPageSize, setNodesPageSize] = useState(20);
  const toastedJobRef = useRef<string>("");

  const jobsQuery = useQuery({
    queryKey: ["proxy-pool-jobs"],
    queryFn: getJobs,
    refetchInterval: (query) => {
      const current = query.state.data?.current;
      return current?.running ? 1000 : 5000;
    },
  });
  const jobProgress = jobToProgress(jobsQuery.data?.current);
  const jobRunning = jobProgress.running;
  const isTestAllJob = jobProgress.type === "test_all";
  const isTestFailedJob = jobProgress.type === "test_failed";
  const isTestJob = isTestAllJob || isTestFailedJob;
  const isRefreshJob = jobProgress.type === "refresh";

  const sourcesQuery = useQuery({ queryKey: ["proxy-pool-sources"], queryFn: listSources, refetchInterval: 15_000 });
  const nodesQuery = useQuery({
    queryKey: ["proxy-pool-nodes", nodesPage, nodesPageSize],
    queryFn: () => listNodes({ page: nodesPage, pageSize: nodesPageSize }),
    refetchInterval: jobRunning ? 3_000 : 10_000,
  });
  const blacklistQuery = useQuery({
    queryKey: ["proxy-pool-blacklist", blacklistPage, blacklistPageSize],
    queryFn: () => listBlacklist({ page: blacklistPage, pageSize: blacklistPageSize }),
    refetchInterval: 15_000,
  });
  const configQuery = useQuery({ queryKey: ["proxy-pool-config"], queryFn: getConfig });

  useEffect(() => {
    const data = configQuery.data;
    if (!data) {
      return;
    }
    setConfigForm({
      basePort: data.basePort ?? 24000,
      maxLatencyMs: data.maxLatencyMs ?? 3000,
      concurrency: data.concurrency ?? 16,
      exportHost: data.exportHost ?? "127.0.0.1",
      exportScheme: data.exportScheme ?? "http",
      blacklistTtlSeconds: data.blacklistTtlSeconds ?? 86400,
      testIntervalSeconds: data.testIntervalSeconds ?? 300,
      refreshIntervalSeconds: data.refreshIntervalSeconds ?? 3600,
      maxSubscriptionExportNodes: data.maxSubscriptionExportNodes ?? 0,
    });
  }, [configQuery.data]);

  function invalidate() {
    void queryClient.invalidateQueries({ queryKey: ["proxy-pool-sources"] });
    void queryClient.invalidateQueries({ queryKey: ["proxy-pool-nodes"] });
    void queryClient.invalidateQueries({ queryKey: ["proxy-pool-blacklist"] });
    void queryClient.invalidateQueries({ queryKey: ["proxy-pool-config"] });
    void queryClient.invalidateQueries({ queryKey: ["proxy-pool-jobs"] });
  }

  useEffect(() => {
    const current = jobsQuery.data?.current;
    if (!current || current.running) {
      return;
    }
    const key = `${current.id}:${current.finishedAt ?? ""}`;
    if (!current.id || toastedJobRef.current === key) {
      return;
    }
    try {
      if (sessionStorage.getItem(`proxy-pool-job-toast:${key}`)) {
        toastedJobRef.current = key;
        return;
      }
    } catch {
      // ignore
    }
    const finishedAt = current.finishedAt ? Date.parse(String(current.finishedAt)) : 0;
    if (finishedAt && Date.now() - finishedAt > 120_000) {
      toastedJobRef.current = key;
      return;
    }
    toastedJobRef.current = key;
    try {
      sessionStorage.setItem(`proxy-pool-job-toast:${key}`, "1");
    } catch {
      // ignore
    }
    invalidate();
    if (current.error) {
      toast.error(current.error);
      return;
    }
    if (current.type === "test_all" || current.type === "test_failed") {
      toast.success(
        t(current.type === "test_failed" ? "proxyPool.testFailedDone" : "proxyPool.testAllDone", {
          healthy: current.healthy,
          tested: current.total || current.done,
          failed: current.failed,
        }),
      );
    } else if (current.type === "refresh") {
      toast.success(
        t("proxyPool.refreshDone", {
          healthy: current.healthy,
          tested: current.done,
          promoted: current.healthy,
        }),
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jobsQuery.data?.current, t]);

  const patchNodeFromTest = useCallback(
    (result: NodeTestResultDTO | { id: string; healthy: false; error: string; testLatencyMs?: number; lastTestAt?: string }) => {
      queryClient.setQueryData<{ items: ProxyPoolNodeDTO[]; page: number; pageSize: number; total: number }>(
        ["proxy-pool-nodes", nodesPage, nodesPageSize],
        (current) => {
          if (!current) {
            return current;
          }
          if ("removed" in result && result.removed) {
            return {
              ...current,
              items: current.items.filter((node) => node.id !== result.id),
              total: Math.max(0, (current.total ?? current.items.length) - 1),
            };
          }
          return {
            ...current,
            items: current.items.map((node) => {
              if (String(node.id) !== String(result.id)) {
                return node;
              }
              return {
                ...node,
                testLatencyMs: "testLatencyMs" in result && typeof result.testLatencyMs === "number" ? result.testLatencyMs : node.testLatencyMs,
                testHistory: "testHistory" in result && Array.isArray(result.testHistory) ? result.testHistory : node.testHistory,
                exitIp: "exitIp" in result && typeof result.exitIp === "string" && result.exitIp ? result.exitIp : node.exitIp,
                lastError: result.healthy ? "" : result.error || node.lastError,
                lastTestAt: "lastTestAt" in result && result.lastTestAt ? result.lastTestAt : new Date().toISOString(),
              };
            }),
          };
        },
      );
    },
    [queryClient, nodesPage, nodesPageSize],
  );

  function resetSourceForm() {
    setEditingSourceId(null);
    setSourceForm({ name: "", url: "", enabled: true, refreshInterval: 3600 });
  }

  function openCreateSource() {
    resetSourceForm();
    setSourceOpen(true);
  }

  function openEditSource(source: ProxyPoolSourceDTO) {
    setEditingSourceId(source.id);
    setSourceForm({
      name: source.name,
      url: "",
      enabled: source.enabled,
      refreshInterval: source.refreshInterval || 3600,
    });
    setSourceOpen(true);
  }

  const saveSourceMutation = useMutation({
    mutationFn: () => {
      if (editingSourceId) {
        return updateSource(editingSourceId, sourceForm);
      }
      return createSource(sourceForm);
    },
    onSuccess: () => {
      setSourceOpen(false);
      resetSourceForm();
      invalidate();
      toast.success(t("proxyPool.sourceSaved"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const saveConfigMutation = useMutation({
    mutationFn: () => updatePoolConfig(configForm),
    onSuccess: () => {
      setConfigOpen(false);
      invalidate();
      toast.success(t("proxyPool.configSaved"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteSource(id),
    onSuccess: () => {
      invalidate();
      toast.success(t("proxyPool.sourceDeleted"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const refreshMutation = useMutation({
    mutationFn: refreshAll,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["proxy-pool-jobs"] });
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const testAllMutation = useMutation({
    mutationFn: testAllNodes,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["proxy-pool-jobs"] });
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const testFailedMutation = useMutation({
    mutationFn: testFailedNodes,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["proxy-pool-jobs"] });
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const testNodeMutation = useMutation({
    mutationFn: (id: string) => testNode(id),
    onSuccess: (result) => {
      patchNodeFromTest(result);
      if (result.removed) {
        toast.error(result.error || t("proxyPool.testNodeRemoved"));
      } else if (result.healthy) {
        toast.success(t("proxyPool.testNodeDone", { latency: result.testLatencyMs }));
      } else {
        toast.error(result.error || t("proxyPool.testNodeFailed"));
      }
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const rowBlacklistMutation = useMutation({
    mutationFn: (key: string) => addBlacklist(key, "manual", configQuery.data?.blacklistTtlSeconds ?? 86400),
    onSuccess: () => {
      invalidate();
      toast.success(t("proxyPool.blacklistAdded"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const addBlacklistMutation = useMutation({
    mutationFn: () => addBlacklist(blacklistKey.trim(), blacklistReason.trim() || "manual", configQuery.data?.blacklistTtlSeconds ?? 86400),
    onSuccess: () => {
      setBlacklistKey("");
      setBlacklistPage(1);
      invalidate();
      toast.success(t("proxyPool.blacklistAdded"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const removeBlacklistMutation = useMutation({
    mutationFn: (key: string) => removeBlacklist(key),
    onSuccess: () => {
      if (blacklist.length <= 1 && blacklistPage > 1) {
        setBlacklistPage((page) => Math.max(1, page - 1));
      }
      invalidate();
      toast.success(t("proxyPool.blacklistRemoved"));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const clearBlacklistMutation = useMutation({
    mutationFn: () => clearBlacklist(),
    onSuccess: (result) => {
      setBlacklistPage(1);
      invalidate();
      toast.success(t("proxyPool.blacklistCleared", { count: result.deleted ?? 0 }));
    },
    onError: (error: Error) => toast.error(error.message || t("proxyPool.operationFailed")),
  });

  const sources = sourcesQuery.data?.items ?? [];
  const nodes = nodesQuery.data?.items ?? [];
  const nodesTotal = nodesQuery.data?.total ?? 0;
  const healthyTotal = nodesQuery.data?.healthyTotal ?? 0;
  const unhealthyTotal = nodesQuery.data?.unhealthyTotal ?? 0;
  const nodesResultPage = nodesQuery.data?.page ?? nodesPage;
  const nodesResultPageSize = nodesQuery.data?.pageSize ?? nodesPageSize;
  const blacklist = blacklistQuery.data?.items ?? [];
  const blacklistTotal = blacklistQuery.data?.total ?? 0;
  const blacklistResultPage = blacklistQuery.data?.page ?? blacklistPage;
  const blacklistResultPageSize = blacklistQuery.data?.pageSize ?? blacklistPageSize;
  const loading = sourcesQuery.isLoading || nodesQuery.isLoading;
  const error = sourcesQuery.error || nodesQuery.error;
  const testConcurrency = Math.max(1, configQuery.data?.concurrency ?? 16);
  const progressTotal = jobProgress.total > 0 ? jobProgress.total : isTestJob ? (isTestFailedJob ? unhealthyTotal : healthyTotal) : jobProgress.total;
  const progressPercent = progressTotal > 0 ? Math.round((jobProgress.done / progressTotal) * 100) : 0;
  const testBusy = jobRunning || refreshMutation.isPending || testAllMutation.isPending || testFailedMutation.isPending;

  function handleTestAll() {
    if (testBusy || healthyTotal === 0) {
      return;
    }
    testAllMutation.mutate();
  }

  function handleTestFailed() {
    if (testBusy || unhealthyTotal === 0) {
      return;
    }
    testFailedMutation.mutate();
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("proxyPool.title")}
        description={t("proxyPool.description")}
        actions={
          <div className="flex flex-col items-end gap-2">
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" variant="outline" onClick={() => setConfigOpen(true)}>
                <Pencil className="size-4" />
                {t("proxyPool.editConfig")}
              </Button>
              <Button type="button" size="sm" variant="secondary" onClick={openCreateSource}>
                <Plus className="size-4" />
                {t("proxyPool.addSource")}
              </Button>
              <Button
                type="button"
                size="sm"
                onClick={() => refreshMutation.mutate()}
                disabled={testBusy}
              >
                {refreshMutation.isPending || (isRefreshJob && jobRunning) ? <Spinner className="size-4" /> : <RefreshCw className="size-4" />}
                {t("proxyPool.refresh")}
              </Button>
            </div>
            {isRefreshJob && (jobRunning || jobProgress.done > 0) ? (
              <div className="w-full min-w-[240px] max-w-sm space-y-1.5 rounded-lg border bg-muted/40 px-3 py-2">
                <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                  <span className="font-medium text-foreground">{t("proxyPool.refresh")}</span>
                  <span className="tabular-nums">
                    {jobProgress.done}/{jobProgress.total || "—"} · {t("proxyPool.healthy")} {jobProgress.healthy}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-background">
                  <div
                    className="h-full rounded-full bg-sky-500 transition-[width] duration-300 ease-out"
                    style={{
                      width: `${jobProgress.total > 0 ? Math.min(100, Math.round((jobProgress.done / jobProgress.total) * 100)) : jobRunning ? 8 : 0}%`,
                    }}
                  />
                </div>
                {jobRunning ? (
                  <div className="text-right text-[11px] tabular-nums text-muted-foreground">
                    {jobProgress.total > 0 ? Math.min(100, Math.round((jobProgress.done / jobProgress.total) * 100)) : 0}%
                  </div>
                ) : null}
              </div>
            ) : null}
          </div>
        }
      />

      {error ? (
        <ErrorState
          message={(error as Error).message || t("proxyPool.loadFailed")}
          onRetry={() => {
            void sourcesQuery.refetch();
            void nodesQuery.refetch();
          }}
        />
      ) : null}

      <section className="space-y-3 rounded-xl border bg-card p-4">
        <div className="flex items-center gap-2">
          <Network className="size-4 text-muted-foreground" />
          <h2 className="text-sm font-medium">{t("proxyPool.config")}</h2>
        </div>
        <div className="grid gap-2 text-sm text-muted-foreground sm:grid-cols-2 lg:grid-cols-3">
          <div>
            {t("proxyPool.basePort")}: {configQuery.data?.basePort ?? "-"}
          </div>
          <div>
            {t("proxyPool.maxLatency")}: {configQuery.data?.maxLatencyMs ?? "-"} ms
          </div>
          <div>
            {t("proxyPool.concurrency")}: {configQuery.data?.concurrency ?? "-"}
          </div>
          <div>
            {t("proxyPool.export")}: {configQuery.data ? `${configQuery.data.exportScheme}://${configQuery.data.exportHost}` : "-"}
          </div>
          <div>
            {t("proxyPool.blacklistTtl")}: {configQuery.data?.blacklistTtlSeconds ?? "-"} s
          </div>
          <div>
            {t("proxyPool.testInterval")}: {configQuery.data?.testIntervalSeconds ?? "-"} s
          </div>
          <div>
            {t("proxyPool.poolRefreshInterval")}: {configQuery.data?.refreshIntervalSeconds ?? "-"} s
          </div>
          <div>
            {t("proxyPool.maxSubscriptionExport")}:{" "}
            {configQuery.data
              ? configQuery.data.maxSubscriptionExportNodes > 0
                ? configQuery.data.maxSubscriptionExportNodes
                : t("proxyPool.maxSubscriptionExportAuto")
              : "—"}
          </div>
          <div>
            {t("proxyPool.validNodes")}: {nodesQuery.data ? healthyTotal : "—"}
          </div>
        </div>
      </section>

      <section className="space-y-3 rounded-xl border bg-card p-4">
        <h2 className="text-sm font-medium">{t("proxyPool.sources")}</h2>
        {loading ? (
          <div className="flex justify-center py-8">
            <Spinner />
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("proxyPool.name")}</TableHead>
                <TableHead>{t("proxyPool.enabled")}</TableHead>
                <TableHead>{t("proxyPool.refreshInterval")}</TableHead>
                <TableHead>{t("proxyPool.lastError")}</TableHead>
                <TableHead className="w-[120px]" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {sources.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-center text-muted-foreground">
                    {t("proxyPool.noSources")}
                  </TableCell>
                </TableRow>
              ) : (
                sources.map((source: ProxyPoolSourceDTO) => (
                  <TableRow key={source.id}>
                    <TableCell className="font-medium">{source.name}</TableCell>
                    <TableCell>
                      {source.enabled ? <Badge variant="secondary">{t("proxyPool.enabled")}</Badge> : <Badge variant="outline">off</Badge>}
                    </TableCell>
                    <TableCell>{source.refreshInterval}s</TableCell>
                    <TableCell className="max-w-[280px] truncate text-xs text-muted-foreground">{source.lastSyncError || "-"}</TableCell>
                    <TableCell className="whitespace-nowrap text-right">
                      <Button type="button" size="icon" variant="ghost" onClick={() => openEditSource(source)}>
                        <Pencil className="size-4" />
                      </Button>
                      <Button type="button" size="icon" variant="ghost" onClick={() => deleteMutation.mutate(source.id)}>
                        <Trash2 className="size-4" />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        )}
      </section>

      <section className="space-y-3 rounded-xl border bg-card p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-medium">{t("proxyPool.nodes")}</h2>
          <div className="flex flex-col items-end gap-2 sm:min-w-[320px]">
            <div className="flex flex-wrap items-center justify-end gap-2">
              <div className="text-xs text-muted-foreground">
                {t("proxyPool.testAllHint", { concurrency: testConcurrency, count: healthyTotal })}
              </div>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => handleTestAll()}
                disabled={testBusy || healthyTotal === 0}
              >
                {(jobRunning && isTestAllJob) || testAllMutation.isPending ? <Spinner className="size-4" /> : <Activity className="size-4" />}
                {t("proxyPool.testAll")}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => handleTestFailed()}
                disabled={testBusy || unhealthyTotal === 0}
              >
                {(jobRunning && isTestFailedJob) || testFailedMutation.isPending ? <Spinner className="size-4" /> : <Activity className="size-4" />}
                {t("proxyPool.testFailed")}
              </Button>
            </div>
            {isTestJob && (jobRunning || jobProgress.done > 0) ? (
              <div className="w-full space-y-1.5 rounded-lg border bg-muted/40 px-3 py-2">
                <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                  <span className="font-medium text-foreground">
                    {isTestFailedJob ? t("proxyPool.testFailed") : t("proxyPool.testAll")}
                  </span>
                  <span className="tabular-nums">
                    {jobProgress.done}/{progressTotal || jobProgress.total || "—"} · {t("proxyPool.healthy")} {jobProgress.healthy} ·{" "}
                    {t("proxyPool.unhealthy")} {jobProgress.failed}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-background">
                  <div
                    className={`h-full rounded-full transition-[width] duration-300 ease-out ${isTestFailedJob ? "bg-amber-500" : "bg-emerald-500"}`}
                    style={{
                      width: `${
                        jobRunning
                          ? progressPercent
                          : progressTotal > 0 && jobProgress.done >= progressTotal
                            ? 100
                            : progressPercent
                      }%`,
                    }}
                  />
                </div>
                {jobRunning ? <div className="text-right text-[11px] tabular-nums text-muted-foreground">{progressPercent}%</div> : null}
              </div>
            ) : null}
          </div>
        </div>
        <Table className="min-w-[1080px] table-fixed text-xs">
          <TableHeader>
            <TableRow>
              <TableHead className="w-[22%] min-w-[160px]">{t("proxyPool.name")}</TableHead>
              <TableHead className="w-[72px] whitespace-nowrap">{t("proxyPool.port")}</TableHead>
              <TableHead className="w-[88px] whitespace-nowrap">{t("proxyPool.admissionLatency")}</TableHead>
              <TableHead className="w-[168px] whitespace-nowrap">{t("proxyPool.testLatency")}</TableHead>
              <TableHead className="w-[88px] whitespace-nowrap">{t("proxyPool.status")}</TableHead>
              <TableHead className="w-[132px] whitespace-nowrap">{t("proxyPool.exitIp")}</TableHead>
              <TableHead className="w-[18%] min-w-[140px]">{t("proxyPool.lastError")}</TableHead>
              <TableHead className="w-[96px] whitespace-nowrap text-right">{t("proxyPool.actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {nodes.length === 0 ? (
              <TableRow>
                <TableCell colSpan={8} className="text-center text-muted-foreground">
                  {t("proxyPool.noNodes")}
                </TableCell>
              </TableRow>
            ) : (
              nodes.map((node) => {
                const nodeId = String(node.id);
                const displayName = node.name || node.nodeKey.slice(0, 8);
                const rowTesting = testNodeMutation.isPending && testNodeMutation.variables === nodeId;
                return (
                  <TableRow key={node.id}>
                    <TableCell className="max-w-0 truncate font-medium" title={displayName}>
                      {displayName}
                    </TableCell>
                    <TableCell className="whitespace-nowrap tabular-nums text-muted-foreground">{node.port || "-"}</TableCell>
                    <TableCell className="whitespace-nowrap tabular-nums">{node.latencyMs > 0 ? `${node.latencyMs}ms` : "-"}</TableCell>
                    <TableCell
                      className="whitespace-nowrap font-mono text-[11px] tabular-nums text-muted-foreground"
                      title={formatTestHistory(node.testHistory, node.testLatencyMs)}
                    >
                      {formatTestHistory(node.testHistory, node.testLatencyMs)}
                    </TableCell>
                    <TableCell className="whitespace-nowrap">
                      {node.blacklisted ? (
                        <Badge variant="destructive" className="whitespace-nowrap">
                          {t("proxyPool.blacklisted")}
                        </Badge>
                      ) : node.healthy ? (
                        <Badge variant="secondary" className="whitespace-nowrap">
                          {t("proxyPool.healthy")}
                        </Badge>
                      ) : (
                        <Badge variant="outline" className="whitespace-nowrap">
                          {t("proxyPool.unhealthy")}
                        </Badge>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-[11px] tabular-nums" title={node.exitIp || undefined}>
                      {node.exitIp || "-"}
                    </TableCell>
                    <TableCell className="max-w-0 truncate text-[11px] text-muted-foreground" title={node.lastError || undefined}>
                      {node.lastError || "-"}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right">
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-8 px-2"
                        onClick={() => testNodeMutation.mutate(nodeId)}
                        disabled={testBusy || testNodeMutation.isPending || node.blacklisted}
                      >
                        {rowTesting ? <Spinner className="size-4" /> : <Activity className="size-4" />}
                        {t("proxyPool.testNode")}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-8 px-2"
                        onClick={() => rowBlacklistMutation.mutate(node.nodeKey)}
                        disabled={node.blacklisted || !node.nodeKey || rowBlacklistMutation.isPending}
                      >
                        {rowBlacklistMutation.isPending && rowBlacklistMutation.variables === node.nodeKey ? (
                          <Spinner className="size-4" />
                        ) : (
                          <Ban className="size-4" />
                        )}
                        {t("proxyPool.blacklistNode")}
                      </Button>
                    </TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
        {nodesTotal > 0 ? (
          <Pagination
            page={nodesResultPage}
            pageSize={nodesResultPageSize}
            total={nodesTotal}
            onPageChange={setNodesPage}
            onPageSizeChange={(value) => {
              setNodesPageSize(value);
              setNodesPage(1);
            }}
          />
        ) : null}
      </section>

      <section className="space-y-3 rounded-xl border bg-card p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-medium">{t("proxyPool.blacklist")}</h2>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              if (window.confirm(t("proxyPool.clearBlacklistConfirm"))) {
                clearBlacklistMutation.mutate();
              }
            }}
            disabled={clearBlacklistMutation.isPending || blacklistTotal === 0}
          >
            {clearBlacklistMutation.isPending ? <Spinner className="size-4" /> : <Trash2 className="size-4" />}
            {t("proxyPool.deleteAllBlacklist")}
          </Button>
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <div className="space-y-1.5">
            <Label>{t("proxyPool.blacklistKey")}</Label>
            <Input value={blacklistKey} onChange={(e) => setBlacklistKey(e.target.value)} placeholder="node key" className="w-56" />
          </div>
          <div className="space-y-1.5">
            <Label>{t("proxyPool.blacklistReason")}</Label>
            <Input value={blacklistReason} onChange={(e) => setBlacklistReason(e.target.value)} className="w-40" />
          </div>
          <Button type="button" size="sm" onClick={() => addBlacklistMutation.mutate()} disabled={!blacklistKey.trim() || addBlacklistMutation.isPending}>
            {addBlacklistMutation.isPending ? <Spinner className="size-4" /> : <Plus className="size-4" />}
            {t("proxyPool.addBlacklist")}
          </Button>
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("proxyPool.blacklistKey")}</TableHead>
              <TableHead>{t("proxyPool.blacklistReason")}</TableHead>
              <TableHead>{t("proxyPool.until")}</TableHead>
              <TableHead className="w-[72px]" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {blacklist.length === 0 ? (
              <TableRow>
                <TableCell colSpan={4} className="text-center text-muted-foreground">
                  {t("proxyPool.noBlacklist")}
                </TableCell>
              </TableRow>
            ) : (
              blacklist.map((entry) => (
                <TableRow key={entry.key}>
                  <TableCell className="font-mono text-xs">{entry.key}</TableCell>
                  <TableCell>{entry.reason}</TableCell>
                  <TableCell className="text-xs text-muted-foreground">{entry.until ? new Date(entry.until).toLocaleString() : "-"}</TableCell>
                  <TableCell className="whitespace-nowrap text-right">
                    <Button type="button" size="icon" variant="ghost" onClick={() => removeBlacklistMutation.mutate(entry.key)}>
                      <Trash2 className="size-4" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
        {blacklistTotal > 0 ? (
          <Pagination
            page={blacklistResultPage}
            pageSize={blacklistResultPageSize}
            total={blacklistTotal}
            onPageChange={setBlacklistPage}
            onPageSizeChange={(value) => {
              setBlacklistPageSize(value);
              setBlacklistPage(1);
            }}
          />
        ) : null}
      </section>

      <Dialog open={configOpen} onOpenChange={setConfigOpen}>
        <DialogContent>
            <DialogHeader>
              <DialogTitle>{t("proxyPool.editConfig")}</DialogTitle>
              <DialogDescription>{t("proxyPool.editConfigHelp")}</DialogDescription>
            </DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5">
              <Label>{t("proxyPool.basePort")}</Label>
              <Input
                type="number"
                min={1024}
                max={65000}
                value={configForm.basePort}
                onChange={(e) => setConfigForm({ ...configForm, basePort: Number(e.target.value) || 24000 })}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.maxLatency")}</Label>
              <Input
                type="number"
                min={100}
                max={60000}
                value={configForm.maxLatencyMs}
                onChange={(e) => setConfigForm({ ...configForm, maxLatencyMs: Number(e.target.value) || 3000 })}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.concurrency")}</Label>
              <Input
                type="number"
                min={1}
                max={256}
                value={configForm.concurrency}
                onChange={(e) => setConfigForm({ ...configForm, concurrency: Number(e.target.value) || 16 })}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.export")}</Label>
              <div className="flex gap-2">
                <Input
                  value={configForm.exportScheme}
                  onChange={(e) => setConfigForm({ ...configForm, exportScheme: e.target.value || "http" })}
                  className="w-24"
                  placeholder="http"
                />
                <Input
                  value={configForm.exportHost}
                  onChange={(e) => setConfigForm({ ...configForm, exportHost: e.target.value || "127.0.0.1" })}
                  placeholder="127.0.0.1"
                />
              </div>
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.blacklistTtl")}</Label>
              <Input
                type="number"
                min={60}
                max={604800}
                value={configForm.blacklistTtlSeconds}
                onChange={(e) => setConfigForm({ ...configForm, blacklistTtlSeconds: Number(e.target.value) || 86400 })}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.maxSubscriptionExport")}</Label>
              <Input
                type="number"
                min={0}
                max={100000}
                value={configForm.maxSubscriptionExportNodes}
                onChange={(e) => setConfigForm({ ...configForm, maxSubscriptionExportNodes: Math.max(0, Number(e.target.value) || 0) })}
              />
              <p className="text-xs text-muted-foreground">{t("proxyPool.maxSubscriptionExportHelp")}</p>
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.testInterval")}</Label>
              <Input
                type="number"
                min={60}
                max={86400}
                value={configForm.testIntervalSeconds}
                onChange={(e) => setConfigForm({ ...configForm, testIntervalSeconds: Number(e.target.value) || 300 })}
              />
              <p className="text-xs text-muted-foreground">{t("proxyPool.testIntervalHelp")}</p>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="secondary" onClick={() => setConfigOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="button" disabled={saveConfigMutation.isPending} onClick={() => saveConfigMutation.mutate()}>
              {saveConfigMutation.isPending ? <Spinner className="size-4" /> : null}
              {t("common.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={sourceOpen}
        onOpenChange={(open) => {
          setSourceOpen(open);
          if (!open) {
            resetSourceForm();
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editingSourceId ? t("proxyPool.editSource") : t("proxyPool.addSource")}</DialogTitle>
            <DialogDescription>{t("proxyPool.addSourceHelp")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5">
              <Label>{t("proxyPool.name")}</Label>
              <Input value={sourceForm.name} onChange={(e) => setSourceForm({ ...sourceForm, name: e.target.value })} />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.subscriptionURL")}</Label>
              <Input
                type="password"
                autoComplete="new-password"
                value={sourceForm.url}
                onChange={(e) => setSourceForm({ ...sourceForm, url: e.target.value })}
                placeholder={editingSourceId ? t("proxyPool.keepConfigured") : "https://..."}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("proxyPool.refreshInterval")}</Label>
              <Input
                type="number"
                min={60}
                max={86400}
                value={sourceForm.refreshInterval}
                onChange={(e) => setSourceForm({ ...sourceForm, refreshInterval: Number(e.target.value) || 3600 })}
              />
            </div>
            <div className="flex items-center justify-between rounded-lg border px-3 py-2">
              <Label>{t("proxyPool.enabled")}</Label>
              <Switch checked={sourceForm.enabled} onCheckedChange={(enabled) => setSourceForm({ ...sourceForm, enabled })} />
            </div>
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="secondary"
              onClick={() => {
                setSourceOpen(false);
                resetSourceForm();
              }}
            >
              {t("common.cancel")}
            </Button>
            <Button
              type="button"
              disabled={
                !sourceForm.name.trim() ||
                (!editingSourceId && !sourceForm.url.trim()) ||
                saveSourceMutation.isPending
              }
              onClick={() => saveSourceMutation.mutate()}
            >
              {saveSourceMutation.isPending ? <Spinner className="size-4" /> : null}
              {t("common.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
