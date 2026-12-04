"use client";

import {
  Background,
  Controls,
  MarkerType,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type OnNodesChange,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { usePathname } from "next/navigation";
import { useCallback, useEffect, useMemo, useState } from "react";
import AuthControls from "./auth-controls";
import ClusterRegistration from "./cluster-registration";
import { filterByNamespace, issueNamespace, issueNamespaces } from "../lib/security-scope";

type ClusterSummary = {
  namespaces: number;
  pods: number;
  services: number;
  observedAt: string;
};

type ClusterTopologyNode = {
  id: string;
  kind: "Namespace" | "Pod" | "Service" | "ServiceAccount";
  name: string;
  namespace?: string;
  description: string;
  status?: string;
};

type ClusterTopology = {
  nodes: ClusterTopologyNode[];
  edges: {
    id: string;
    source: string;
    target: string;
    relationship: string;
  }[];
  observedAt: string;
};

type SecurityIssue = {
  id: string;
  ruleId: string;
  severity: "critical" | "high" | "medium" | "low";
  category: string;
  assessment: string;
  cvss: string;
  references: {
    framework: string;
    control: string;
    url: string;
  }[];
  title: string;
  resource: {
    kind: string;
    namespace: string;
    name: string;
    container?: string;
  };
  summary: string;
  cause: string;
  impact: string;
  recommendation: string;
  exampleYaml: string;
};

type SecurityReport = {
  issues: SecurityIssue[];
  observedAt: string;
};

type SecurityPosture = {
  score: number;
  status: string;
  summary: string;
  statusClassName: string;
  statusBadgeClassName: string;
  counts: Record<SecurityIssue["severity"], number>;
  riskPoints: number;
  triggeredRuleCount: number;
};

type LoadState = "loading" | "ready" | "error" | "empty" | "unselected";
type AgentTarget = { workspace: string; cluster: string };
type AgentDocument<T> = { clusterName: string; agentRegistered: boolean; document: T | null; receivedAt: string | null; stale: boolean };
type AgentSummaryResponse = { clusterName: string; agentRegistered: boolean; summary: (ClusterSummary & { receivedAt: string }) | null; stale: boolean };
type IssueFilter = "all" | SecurityIssue["severity"];
type DashboardView = "home" | "cluster-map" | "security";
type MapEdgeShape = "straight" | "default";

const securityPenaltyBySeverity: Record<SecurityIssue["severity"], number> = {
  critical: 30,
  high: 15,
  medium: 5,
  low: 1,
};

const severityMeta: Record<
  SecurityIssue["severity"],
  { label: string; className: string }
> = {
  critical: { label: "심각", className: "bg-fuchsia-100 text-fuchsia-800" },
  high: { label: "높음", className: "bg-rose-100 text-rose-800" },
  medium: { label: "보통", className: "bg-amber-100 text-amber-800" },
  low: { label: "낮음", className: "bg-sky-100 text-sky-800" },
};

const topologyMeta: Record<
  ClusterTopologyNode["kind"],
  {
    term: string;
    friendlyLabel: string;
    helpText: string;
    className: string;
    badgeClassName: string;
  }
> = {
  Namespace: {
    term: "Namespace",
    friendlyLabel: "작업 공간",
    helpText: "클러스터 안의 리소스를 팀·환경·용도별로 나누는 공간입니다.",
    className: "border-blue-300 bg-blue-50 text-slate-800",
    badgeClassName: "bg-blue-100 text-blue-700",
  },
  Service: {
    term: "Service",
    friendlyLabel: "접속 주소",
    helpText:
      "Pod가 바뀌어도 같은 주소로 앱에 연결할 수 있게 해 주는 리소스입니다.",
    className: "border-blue-300 bg-white text-slate-800",
    badgeClassName: "bg-blue-100 text-blue-700",
  },
  Pod: {
    term: "Pod",
    friendlyLabel: "실행 중인 앱",
    helpText: "컨테이너가 실제로 실행되는 가장 작은 Kubernetes 단위입니다.",
    className: "border-slate-300 bg-white text-slate-800",
    badgeClassName: "bg-emerald-100 text-emerald-700",
  },
  ServiceAccount: {
    term: "ServiceAccount",
    friendlyLabel: "앱 계정",
    helpText: "Pod 안의 앱이 Kubernetes API를 사용할 때 쓰는 전용 계정입니다.",
    className: "border-amber-300 bg-white text-slate-800",
    badgeClassName: "bg-amber-100 text-amber-700",
  },
};

async function fetchJSON<T>(path: string, signal: AbortSignal): Promise<T> {
  const response = await fetch(path, {
    signal,
    cache: "no-store",
  });

  if (!response.ok) {
    throw new Error(`The ${path} request failed.`);
  }

  return (await response.json()) as T;
}

function formatObservedAt(observedAt?: string) {
  if (!observedAt) {
    return null;
  }

  return new Intl.DateTimeFormat("ko-KR", {
    dateStyle: "medium",
    timeStyle: "medium",
  }).format(new Date(observedAt));
}

function resourceLabel(issue: SecurityIssue) {
  const container = issue.resource.container
    ? ` · 컨테이너 ${issue.resource.container}`
    : "";
  const prefix = issue.resource.namespace ? `${issue.resource.namespace} / ` : "";
  return `${prefix}${issue.resource.name}${container}`;
}

function calculateSecurityPosture(issues: SecurityIssue[]): SecurityPosture {
  const counts: SecurityPosture["counts"] = {
    critical: 0,
    high: 0,
    medium: 0,
    low: 0,
  };

  for (const issue of issues) {
    counts[issue.severity] += 1;
  }

  const riskPoints = (Object.keys(counts) as SecurityIssue["severity"][]).reduce(
    (total, severity) => total + counts[severity] * securityPenaltyBySeverity[severity],
    0,
  );
  const score = Math.max(0, 100 - riskPoints);
  const triggeredRuleCount = new Set(issues.map((issue) => issue.ruleId)).size;

  if (score >= 85) {
    return {
      score,
      status: "양호",
      summary: "현재 점검 범위에서 우선 조치가 필요한 설정 위험이 적습니다.",
      statusClassName: "text-emerald-600",
      statusBadgeClassName: "bg-emerald-100 text-emerald-800",
      counts,
      riskPoints,
      triggeredRuleCount,
    };
  }

  if (score >= 65) {
    return {
      score,
      status: "확인 필요",
      summary: "낮거나 중간 수준의 설정 위험을 확인해 보세요.",
      statusClassName: "text-amber-600",
      statusBadgeClassName: "bg-amber-100 text-amber-800",
      counts,
      riskPoints,
      triggeredRuleCount,
    };
  }

  if (score >= 40) {
    return {
      score,
      status: "주의",
      summary: "중간 이상 위험 항목을 우선순위에 따라 보완해야 합니다.",
      statusClassName: "text-orange-600",
      statusBadgeClassName: "bg-orange-100 text-orange-800",
      counts,
      riskPoints,
      triggeredRuleCount,
    };
  }

  return {
    score,
    status: "위험",
    summary: "높은 위험도 항목이 있거나 설정 위험이 누적되어 우선 조치가 필요합니다.",
    statusClassName: "text-rose-600",
    statusBadgeClassName: "bg-rose-100 text-rose-800",
    counts,
    riskPoints,
    triggeredRuleCount,
  };
}

function SecurityStatusGauge({
  posture,
  isLoading,
  securityHref,
}: {
  posture: SecurityPosture | null;
  isLoading: boolean;
  securityHref: string;
}) {
  const score = posture?.score ?? 50;
  const needleAngle = 180 - score * 1.8;
  const needleRadians = (needleAngle * Math.PI) / 180;
  const needleX = 120 + 62 * Math.cos(needleRadians);
  const needleY = 120 - 62 * Math.sin(needleRadians);

  return (
    <section
      className="home-security-gauge mt-6 grid overflow-hidden border border-slate-200 bg-white lg:grid-cols-[minmax(290px,0.8fr)_minmax(0,1.2fr)]"
      aria-labelledby="security-gauge-title"
    >
      <div className="flex flex-col items-center justify-center border-b border-slate-200 bg-slate-50 px-5 py-7 lg:border-r lg:border-b-0">
        <p className="text-xs font-bold uppercase tracking-wide text-slate-500">
          Security posture
        </p>
        <svg
          className="mt-3 h-auto w-full max-w-[300px]"
          viewBox="0 0 240 148"
          role="img"
          aria-label={
            isLoading
              ? "보안 상태를 계산하는 중"
              : `보안 상태 지수 ${posture?.score ?? 0}점, ${posture?.status ?? "확인 중"}`
          }
        >
          <path d="M 27 120 A 93 93 0 0 1 54.2 54.2" fill="none" stroke="#e53935" strokeWidth="18" />
          <path d="M 59.1 50.2 A 93 93 0 0 1 115.9 27" fill="none" stroke="#fb8c00" strokeWidth="18" />
          <path d="M 124.1 27 A 93 93 0 0 1 180.9 50.2" fill="none" stroke="#fbc02d" strokeWidth="18" />
          <path d="M 185.8 54.2 A 93 93 0 0 1 213 120" fill="none" stroke="#43a047" strokeWidth="18" />
          <path d="M 38 120 A 82 82 0 0 1 202 120" fill="none" stroke="#e5e7eb" strokeWidth="2" />
          {!isLoading && posture && (
            <>
              <line
                x1="120"
                y1="120"
                x2={needleX}
                y2={needleY}
                stroke="#263238"
                strokeWidth="4"
                strokeLinecap="round"
              />
              <circle cx="120" cy="120" r="9" fill="#263238" />
              <circle cx="120" cy="120" r="4" fill="#ffffff" />
            </>
          )}
          <text x="28" y="142" fill="#6b7280" fontSize="10" fontWeight="700">
            위험
          </text>
          <text
            x="120"
            y="52"
            fill="#6b7280"
            fontSize="10"
            fontWeight="700"
            textAnchor="middle"
          >
            확인
          </text>
          <text x="191" y="142" fill="#6b7280" fontSize="10" fontWeight="700">
            양호
          </text>
        </svg>
        <div className="-mt-5 text-center">
          <p className="text-xs font-semibold text-slate-500">보안 상태 지수</p>
          <p className={`mt-1 text-4xl font-bold tracking-tight ${posture?.statusClassName ?? "text-slate-400"}`}>
            {isLoading ? "-" : posture?.score ?? "-"}
            <span className="ml-1 text-base font-medium text-slate-400">/ 100</span>
          </p>
        </div>
      </div>

      <div className="p-5 sm:p-6">
        <div className="flex flex-col gap-3 border-b border-slate-200 pb-5 sm:flex-row sm:items-start sm:justify-between">
          <div>
            <p className="text-xs font-bold uppercase tracking-wide text-blue-700">
              Configuration assessment
            </p>
            <h2 id="security-gauge-title" className="mt-1 text-xl font-bold text-slate-900">
              보안 상태 측정기
            </h2>
            <p className="mt-2 text-sm leading-6 text-slate-600">
              보안 설정 확인에서 탐지한 위험도별 항목을 빠르게 요약합니다.
            </p>
          </div>
          <span className={`w-fit px-3 py-1.5 text-sm font-bold ${posture?.statusBadgeClassName ?? "bg-slate-100 text-slate-600"}`}>
            {isLoading ? "계산 중" : posture?.status ?? "확인 중"}
          </span>
        </div>

        {isLoading || !posture ? (
          <p className="py-8 text-sm text-slate-500">보안 설정 결과를 불러오는 중입니다.</p>
        ) : (
          <>
            <p className={`mt-5 text-base font-bold ${posture.statusClassName}`}>
              {posture.summary}
            </p>
            <div className="mt-5 grid gap-2 sm:grid-cols-4">
              {(
                [
                  ["CRITICAL", posture.counts.critical, "-30", "border-fuchsia-200 bg-fuchsia-50 text-fuchsia-800"],
                  ["HIGH", posture.counts.high, "-15", "border-rose-200 bg-rose-50 text-rose-800"],
                  ["MEDIUM", posture.counts.medium, "-5", "border-amber-200 bg-amber-50 text-amber-800"],
                  ["LOW", posture.counts.low, "-1", "border-sky-200 bg-sky-50 text-sky-800"],
                ] as const
              ).map(([severity, count, penalty, className]) => (
                <div key={severity} className={`border px-3 py-3 ${className}`}>
                  <p className="text-[10px] font-bold tracking-wide">{severity}</p>
                  <p className="mt-1 text-2xl font-bold">{count}</p>
                  <p className="mt-1 text-[11px] font-medium">건당 {penalty}점</p>
                </div>
              ))}
            </div>
            <div className="mt-5 flex flex-col gap-3 border-t border-slate-200 pt-4 text-sm text-slate-600 sm:flex-row sm:items-center sm:justify-between">
              <p>
                탐지 항목 <span className="font-bold text-slate-900">{issuesTotal(posture.counts)}건</span> · 탐지 규칙 <span className="font-bold text-slate-900">{posture.triggeredRuleCount}개</span> · 총 감점 <span className="font-bold text-slate-900">{posture.riskPoints}점</span>
              </p>
              <a href={securityHref} className="font-bold text-blue-700 hover:underline">
                보안 설정 확인으로 이동 →
              </a>
            </div>
            <p className="mt-3 text-xs leading-5 text-slate-500">
              이 지수는 현재 구성 점검 결과를 요약한 KubeCompass 학습용 지표이며, CVSS나 보안 인증 점수가 아닙니다.
            </p>
          </>
        )}
      </div>
    </section>
  );
}

function issuesTotal(counts: SecurityPosture["counts"]) {
  return counts.critical + counts.high + counts.medium + counts.low;
}

function TopologyNodeLabel({ node }: { node: ClusterTopologyNode }) {
  const meta = topologyMeta[node.kind];
  const shortKind =
    node.kind === "Service"
      ? "SVC"
      : node.kind === "ServiceAccount"
        ? "SA"
        : "POD";
  const isRunning = node.kind === "Pod" && node.status === "Running";

  return (
    <div className="group relative min-w-0 outline-none" tabIndex={0}>
      <div
        role="tooltip"
        className="pointer-events-none invisible absolute left-0 top-8 z-50 w-60 rounded-lg bg-slate-950 p-3 text-left text-xs leading-5 text-slate-100 opacity-0 shadow-lg transition group-hover:visible group-hover:opacity-100 group-focus:visible group-focus:opacity-100"
      >
        <p className="font-bold text-white">{meta.friendlyLabel}</p>
        <p className="mt-1 text-slate-300">
          {node.description || meta.helpText}
        </p>
      </div>
      <div className="flex items-start gap-2">
        <span
          className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-[10px] font-black tracking-tight ${meta.badgeClassName}`}
        >
          {shortKind}
        </span>
        <div className="min-w-0 flex-1">
          <p className="text-[10px] font-bold uppercase tracking-[0.12em] opacity-65">
            {meta.term}
          </p>
          <p className="mt-0.5 break-all text-sm font-bold leading-5">
            {node.name}
          </p>
        </div>
      </div>
      <div className="mt-3 flex items-center justify-between gap-2 border-t border-current/10 pt-2 text-[10px] font-medium opacity-75">
        <span className="truncate">{node.namespace}</span>
        {node.status && (
          <span
            className={`shrink-0 rounded-full px-1.5 py-0.5 font-bold ${
              isRunning
                ? "bg-emerald-100 text-emerald-700"
                : "bg-amber-100 text-amber-700"
            }`}
          >
            {node.status}
          </span>
        )}
      </div>
    </div>
  );
}

type NamespaceAreaNodeData = {
  namespace: string;
};

type NamespaceAreaNodeType = Node<NamespaceAreaNodeData, "namespaceArea">;

function NamespaceAreaNode({ data }: NodeProps<NamespaceAreaNodeType>) {
  return (
    <div className="h-full w-full border border-dashed border-blue-200 bg-white/70 p-5 text-slate-700">
      <div className="flex items-start justify-between gap-4">
        <div>
          <p className="text-[10px] font-black uppercase tracking-[0.18em] text-blue-700">
            Namespace / 작업 공간
          </p>
          <p className="mt-1 break-all text-base font-bold">{data.namespace}</p>
        </div>
        <span className="rounded-sm border border-blue-200 bg-white px-2 py-1 text-[10px] font-bold uppercase tracking-wide text-blue-700">
          Scope
        </span>
      </div>
      <p className="mt-1 text-[11px] leading-5 text-slate-500">
        같은 Namespace에 속한 리소스만 이 작업 영역에 표시됩니다.
      </p>
    </div>
  );
}

const nodeTypes = {
  namespaceArea: NamespaceAreaNode,
};

export default function Home() {
  const pathname = usePathname();
  const currentView: DashboardView =
    pathname === "/cluster-map"
      ? "cluster-map"
      : pathname === "/security"
        ? "security"
        : "home";
  const [summary, setSummary] = useState<ClusterSummary | null>(null);
  const [topology, setTopology] = useState<ClusterTopology | null>(null);
  const [securityReport, setSecurityReport] = useState<SecurityReport | null>(
    null,
  );
  const [loadState, setLoadState] = useState<LoadState>("loading");
  const [issueFilter, setIssueFilter] = useState<IssueFilter>("all");
  const [selectedMapNamespace, setSelectedMapNamespace] = useState("all");
  const [mapEdgeShape, setMapEdgeShape] = useState<MapEdgeShape>("straight");
  const [mapNodePositions, setMapNodePositions] = useState<
    Record<string, { x: number; y: number }>
  >({});
  const [selectedSecurityNamespace, setSelectedSecurityNamespace] =
    useState("");
  const [selectedIssueID, setSelectedIssueID] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [agentTarget, setAgentTarget] = useState<AgentTarget | null>(null);
  const [targetReady, setTargetReady] = useState(false);
  const [agentReceivedAt, setAgentReceivedAt] = useState<string | null>(null);
  const [agentStale, setAgentStale] = useState(false);
  const [agentClusterName, setAgentClusterName] = useState<string | null>(null);
  const [agentRegistered, setAgentRegistered] = useState<boolean | null>(null);
  const [homeSecurityState, setHomeSecurityState] = useState<LoadState>("loading");
  const [homeSecurityStale, setHomeSecurityStale] = useState(false);
  const [homeSecurityReceivedAt, setHomeSecurityReceivedAt] = useState<string | null>(null);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      const query = new URLSearchParams(window.location.search);
      setAgentTarget(query.has("workspace") || query.has("cluster")
        ? { workspace: query.get("workspace") ?? "", cluster: query.get("cluster") ?? "" }
        : null);
      setTargetReady(true);
    }, 0);
    return () => window.clearTimeout(timer);
  }, []);

  useEffect(() => {
    if (!targetReady) return;
    const controller = new AbortController();
    let isDisposed = false;
    const timeoutID = window.setTimeout(() => controller.abort(), 12_000);

    async function loadCurrentView() {
      setLoadState("loading");
      setSummary(null);
      setTopology(null);
      setSecurityReport(null);
      setAgentReceivedAt(null);
      setAgentStale(false);
      setAgentClusterName(null);
      setAgentRegistered(null);
      setHomeSecurityState("loading");
      setHomeSecurityStale(false);
      setHomeSecurityReceivedAt(null);

      try {
        if (!agentTarget) {
          setLoadState("unselected");
          setHomeSecurityState("unselected");
          return;
        }
        const base = `/api/v1/workspaces/${encodeURIComponent(agentTarget.workspace)}/clusters/${encodeURIComponent(agentTarget.cluster)}`;
        if (currentView !== "home") {
          const kind = currentView === "cluster-map" ? "topology" : "security";
          const result = await fetchJSON<AgentDocument<ClusterTopology | SecurityReport>>(`${base}/${kind}`, controller.signal);
          if (isDisposed) return;
          setAgentReceivedAt(result.receivedAt);
          setAgentStale(result.stale);
          setAgentClusterName(result.clusterName);
          setAgentRegistered(result.agentRegistered ?? null);
          if (!result.document) {
            setLoadState("empty");
            return;
          }
          if (kind === "topology") setTopology(result.document as ClusterTopology);
          else setSecurityReport(result.document as SecurityReport);
        } else {
          const [summaryResult, securityResult] = await Promise.allSettled([
            fetchJSON<AgentSummaryResponse>(`${base}/summary`, controller.signal),
            fetchJSON<AgentDocument<SecurityReport>>(`${base}/security`, controller.signal),
          ]);
          if (isDisposed) return;
          if (summaryResult.status === "fulfilled") {
            const result = summaryResult.value;
            setSummary(result.summary);
            setAgentClusterName(result.clusterName ?? null);
            setAgentRegistered(result.agentRegistered ?? null);
            setAgentStale(result.stale);
            setAgentReceivedAt(result.summary?.receivedAt ?? null);
            setLoadState(result.summary ? "ready" : "empty");
          } else setLoadState("error");
          if (securityResult.status === "fulfilled") {
            const result = securityResult.value;
            setSecurityReport(result.document);
            setHomeSecurityState(result.document ? "ready" : "empty");
            setHomeSecurityStale(result.stale);
            setHomeSecurityReceivedAt(result.receivedAt);
            if (summaryResult.status !== "fulfilled" || !summaryResult.value.clusterName) {
              setAgentClusterName(result.clusterName);
              setAgentRegistered(result.agentRegistered ?? null);
            }
          } else setHomeSecurityState("error");
          return;
        }
        if (!isDisposed) setLoadState("ready");
      } catch {
        if (!isDisposed) {
          setSummary(null);
          setTopology(null);
          setSecurityReport(null);
          setLoadState("error");
        }
      } finally {
        window.clearTimeout(timeoutID);
      }
    }

    void loadCurrentView();

    return () => {
      isDisposed = true;
      window.clearTimeout(timeoutID);
      controller.abort();
    };
  }, [currentView, reloadKey, targetReady, agentTarget]);

  const cards = [
    {
      label: "Namespace",
      helper: "전체 작업 공간",
      value: summary?.namespaces,
    },
    { label: "Pod", helper: "전체 실행 단위", value: summary?.pods },
    { label: "Service", helper: "전체 접속 주소", value: summary?.services },
  ];

  const mapNamespaceNames = useMemo(
    () =>
      (topology?.nodes ?? [])
        .filter((node) => node.kind === "Namespace")
        .map((node) => node.name)
        .sort((left, right) => left.localeCompare(right)),
    [topology],
  );

  const mapTopology = useMemo(() => {
    if (!topology || selectedMapNamespace === "all") {
      return topology;
    }

    const nodes = topology.nodes.filter(
      (node) =>
        node.kind === "Namespace"
          ? node.name === selectedMapNamespace
          : node.namespace === selectedMapNamespace,
    );
    const visibleNodeIDs = new Set(nodes.map((node) => node.id));

    return {
      ...topology,
      nodes,
      edges: topology.edges.filter(
        (edge) =>
          visibleNodeIDs.has(edge.source) && visibleNodeIDs.has(edge.target),
      ),
    };
  }, [selectedMapNamespace, topology]);

  const issues = useMemo(() => securityReport?.issues ?? [], [securityReport]);
  const homeSecurityPosture = useMemo(
    () => (securityReport ? calculateSecurityPosture(securityReport.issues) : null),
    [securityReport],
  );
  const securityNamespaceNames = useMemo(
    () => issueNamespaces(issues),
    [issues],
  );
  const securityScopeIssues = useMemo(
    () => filterByNamespace(issues, selectedSecurityNamespace),
    [issues, selectedSecurityNamespace],
  );
  const filteredIssues = useMemo(
    () =>
      issueFilter === "all"
        ? securityScopeIssues
        : securityScopeIssues.filter(
            (issue) => issue.severity === issueFilter,
          ),
    [issueFilter, securityScopeIssues],
  );
  const selectedIssue = useMemo(
    () =>
      filteredIssues.find((issue) => issue.id === selectedIssueID) ??
      filteredIssues[0] ??
      null,
    [filteredIssues, selectedIssueID],
  );
  const securityMetrics: {
    label: string;
    helper: string;
    value: number;
    valueClassName: string;
    filter: IssueFilter | null;
  }[] = [
    {
      label: "CRITICAL",
      helper: "CVE 연동 시 표시",
      value: 0,
      valueClassName: "text-fuchsia-700",
      filter: "critical",
    },
    {
      label: "HIGH",
      helper: "우선 확인",
      value: securityScopeIssues.filter((issue) => issue.severity === "high")
        .length,
      valueClassName: "text-orange-500",
      filter: "high",
    },
    {
      label: "MEDIUM",
      helper: "설정 보완",
      value: securityScopeIssues.filter(
        (issue) => issue.severity === "medium",
      ).length,
      valueClassName: "text-amber-500",
      filter: "medium",
    },
    {
      label: "LOW",
      helper: "학습용 확인",
      value: securityScopeIssues.filter((issue) => issue.severity === "low")
        .length,
      valueClassName: "text-sky-600",
      filter: "low",
    },
    {
      label: "UNKNOWN",
      helper: "분류 불가",
      value: 0,
      valueClassName: "text-slate-400",
      filter: null,
    },
    {
      label: "TOTAL",
      helper: "선택한 범위",
      value: securityScopeIssues.length,
      valueClassName: "text-slate-900",
      filter: "all",
    },
  ];

  const graphNodes = useMemo<Node[]>(() => {
    if (!mapTopology) {
      return [];
    }

    const columnByKind: Record<
      Exclude<ClusterTopologyNode["kind"], "Namespace">,
      number
    > = {
      Service: 54,
      Pod: 330,
      ServiceAccount: 606,
    };
    const nodePositionByID = new Map<string, { x: number; y: number }>();
    const namespaceAreas: Node[] = [];
    const namespaceNodes = mapTopology.nodes
      .filter((node) => node.kind === "Namespace")
      .sort((left, right) => left.name.localeCompare(right.name));
    let rowStartY = 20;

    for (const namespaceNode of namespaceNodes) {
      const resourcesByKind: Record<
        Exclude<ClusterTopologyNode["kind"], "Namespace">,
        ClusterTopologyNode[]
      > = {
        Service: [],
        Pod: [],
        ServiceAccount: [],
      };

      for (const node of mapTopology.nodes) {
        if (
          node.namespace === namespaceNode.name &&
          node.kind !== "Namespace"
        ) {
          resourcesByKind[node.kind].push(node);
        }
      }

      for (const resources of Object.values(resourcesByKind)) {
        resources.sort((left, right) => left.name.localeCompare(right.name));
      }

      // ServiceAccount를 이름순으로 놓으면, 실제로는 서로 다른 계정을 쓰는
      // Pod의 연결선이 교차할 수 있습니다. Pod가 사용하는 계정은 같은 순서로
      // 배치해 각 "계정 사용" 관계를 바로 따라갈 수 있게 합니다.
      const serviceAccountOrderByID = new Map<string, number>();
      resourcesByKind.Pod.forEach((pod, podIndex) => {
        const accountEdge = mapTopology.edges.find(
          (edge) =>
            edge.relationship === "계정 사용" && edge.source === pod.id,
        );

        if (accountEdge && !serviceAccountOrderByID.has(accountEdge.target)) {
          serviceAccountOrderByID.set(accountEdge.target, podIndex);
        }
      });
      resourcesByKind.ServiceAccount.sort((left, right) => {
        const leftOrder =
          serviceAccountOrderByID.get(left.id) ?? Number.MAX_SAFE_INTEGER;
        const rightOrder =
          serviceAccountOrderByID.get(right.id) ?? Number.MAX_SAFE_INTEGER;

        return leftOrder - rightOrder || left.name.localeCompare(right.name);
      });

      const rowItemCount = Math.max(
        1,
        ...Object.values(resourcesByKind).map((resources) => resources.length),
      );
      const rowHeight = Math.max(250, rowItemCount * 140 + 126);
      // Namespace 배경, 간선, 리소스 카드 순서로 겹치게 합니다.
      namespaceAreas.push({
        id: `namespace-area:${namespaceNode.name}`,
        type: "namespaceArea",
        position: { x: 0, y: rowStartY },
        data: { namespace: namespaceNode.name },
        draggable: false,
        selectable: false,
        connectable: false,
        zIndex: 0,
        style: {
          width: 900,
          height: rowHeight,
          pointerEvents: "none",
        },
      });

      (
        Object.entries(resourcesByKind) as [
          Exclude<ClusterTopologyNode["kind"], "Namespace">,
          ClusterTopologyNode[],
        ][]
      ).forEach(([kind, resources]) => {
        resources.forEach((node, index) => {
          nodePositionByID.set(node.id, {
            x: columnByKind[kind],
            y: rowStartY + 98 + index * 140,
          });
        });
      });

      rowStartY += rowHeight + 56;
    }

    const resourceNodes = mapTopology.nodes
      .filter((node) => node.kind !== "Namespace")
      .map((node, index) => {
        const meta = topologyMeta[node.kind];

        return {
          id: node.id,
          position: nodePositionByID.get(node.id) ?? { x: 54, y: index * 140 },
          data: { label: <TopologyNodeLabel node={node} /> },
          sourcePosition: Position.Right,
          targetPosition: Position.Left,
          zIndex: 2,
          style: {
            width: 212,
            borderRadius: 2,
            borderWidth: 1,
            boxShadow: "0 1px 3px rgba(0, 0, 0, 0.18)",
            zIndex: 1,
          },
          className: `${meta.className} cursor-grab active:cursor-grabbing`,
        };
      });

    return [...namespaceAreas, ...resourceNodes];
  }, [mapTopology]);

  const onMapNodesChange = useCallback<OnNodesChange>((changes) => {
    setMapNodePositions((currentPositions) => {
      let nextPositions = currentPositions;

      for (const change of changes) {
        if (change.type !== "position" || !change.position) {
          continue;
        }

        if (nextPositions === currentPositions) {
          nextPositions = { ...currentPositions };
        }

        nextPositions[change.id] = change.position;
      }

      return nextPositions;
    });
  }, []);

  const draggableGraphNodes = useMemo(
    () =>
      graphNodes.map((node) => {
        const position = mapNodePositions[node.id];

        return position ? { ...node, position } : node;
      }),
    [graphNodes, mapNodePositions],
  );

  const graphEdges = useMemo<Edge[]>(() => {
    if (!mapTopology) {
      return [];
    }

    return mapTopology.edges
      .filter((edge) => edge.relationship !== "포함")
      .map((edge) => {
        const isTrafficEdge = edge.relationship === "트래픽 전달";
        const color = isTrafficEdge ? "#326ce5" : "#ea580c";

        return {
          id: edge.id,
          source: edge.source,
          target: edge.target,
          type: mapEdgeShape,
          zIndex: 1,
          markerEnd: { type: MarkerType.ArrowClosed, color },
          style: isTrafficEdge
            ? { stroke: color, strokeWidth: 2 }
            : { stroke: color, strokeWidth: 1.75, strokeDasharray: "6 5" },
        };
      });
  }, [mapEdgeShape, mapTopology]);

  const observedAt = formatObservedAt(summary?.observedAt);
  const mapCounts = useMemo(() => {
    const nodes = mapTopology?.nodes ?? [];
    return {
      namespaces: nodes.filter((node) => node.kind === "Namespace").length,
      services: nodes.filter((node) => node.kind === "Service").length,
      pods: nodes.filter((node) => node.kind === "Pod").length,
      serviceAccounts: nodes.filter((node) => node.kind === "ServiceAccount")
        .length,
    };
  }, [mapTopology]);
  const runningPodCount = useMemo(
    () =>
      (mapTopology?.nodes ?? []).filter(
        (node) => node.kind === "Pod" && node.status === "Running",
      ).length,
    [mapTopology],
  );
  const pageMeta: Record<
    DashboardView,
    { title: string; description: string; eyebrow: string }
  > = {
    home: {
      eyebrow: "CLUSTER OVERVIEW",
      title: "내 클러스터 한눈에 보기",
      description:
        "선택한 클러스터의 Agent 수집 결과를 확인합니다.",
    },
    "cluster-map": {
      eyebrow: "RESOURCE EXPLORER",
      title: "클러스터 맵",
      description:
        "리소스 사이의 연결 관계를 애플리케이션 트리처럼 탐색합니다.",
    },
    security: {
      eyebrow: "SECURITY SCAN",
      title: "보안 설정 확인",
      description:
        "선택한 클러스터의 Kubernetes 설정을 읽기 전용으로 점검합니다.",
    },
  };
  const activePageMeta = pageMeta[currentView];
  const navigationItems: { href: string; label: string; view: DashboardView }[] = [
    { href: "/", label: "홈", view: "home" },
    { href: "/cluster-map", label: "클러스터 맵", view: "cluster-map" },
    { href: "/security", label: "보안 설정 확인", view: "security" },
  ];
  const targetHref = (path: string) => agentTarget
    ? `${path}?workspace=${encodeURIComponent(agentTarget.workspace)}&cluster=${encodeURIComponent(agentTarget.cluster)}`
    : path;

  return (
    <main className="kube-dashboard min-h-screen bg-slate-50 text-slate-950">
      <div className="min-h-screen">
        <header className="kube-topbar flex min-h-16 flex-wrap items-center gap-x-5 gap-y-3 border-b border-slate-200 bg-white px-4 py-3 sm:px-6">
          <a href={targetHref("/")} className="kube-brand flex items-center gap-3">
            <span className="kube-brand-mark flex h-8 w-8 items-center justify-center rounded-lg bg-blue-700 text-sm font-black text-white">
              K
            </span>
            <span className="kube-brand-name text-sm font-black tracking-[0.14em] text-slate-900">
              KUBECOMPASS
            </span>
          </a>
          <span className="kube-topbar-divider hidden h-7 w-px bg-slate-200 sm:block" />
          <p className="kube-topbar-title text-sm font-bold text-slate-700">
            Kubernetes Resource Dashboard
          </p>
          <div
            className="kube-search-hint hidden lg:flex"
            aria-hidden="true"
          >
            <span>⌕</span>
            <span>리소스 탐색</span>
          </div>
          <AuthControls />
          <button
            className="kube-reload-button rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-semibold text-slate-700 shadow-sm transition hover:border-blue-500 hover:text-blue-700 disabled:cursor-wait disabled:opacity-60"
            disabled={loadState === "loading"}
            onClick={() => setReloadKey((key) => key + 1)}
          >
            새로고침
          </button>
        </header>

        <div className="kube-context-bar">
          <div className="kube-context-content">
            <div className="kube-breadcrumb" aria-label="현재 페이지">
              <span className="kube-menu-icon" aria-hidden="true">
                ☰
              </span>
              <span className="kube-breadcrumb-root">KubeCompass</span>
              <span className="kube-breadcrumb-separator" aria-hidden="true">
                ›
              </span>
              <span className="kube-breadcrumb-current">{activePageMeta.title}</span>
            </div>
          <nav
            className="kube-primary-nav flex w-full flex-wrap gap-1 sm:w-auto"
            aria-label="KubeCompass 주요 화면"
          >
            {navigationItems.map((item) => {
              const isActive = item.view === currentView;

              return (
                <a
                  key={item.href}
                  href={targetHref(item.href)}
                  aria-current={isActive ? "page" : undefined}
                  className={`kube-nav-link rounded-md px-3 py-1.5 text-sm font-semibold transition ${
                    isActive
                      ? "bg-blue-700 text-white"
                      : "text-slate-600 hover:bg-slate-100 hover:text-blue-700"
                  }`}
                >
                  {item.label}
                </a>
              );
            })}
          </nav>
          </div>
        </div>

        {currentView === "home" && (
          <section
            className="min-h-[calc(100vh-8rem)]"
            aria-labelledby="cluster-summary-title"
          >
            <div className="border-b border-slate-200 bg-white">
              <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3 px-5 py-4 sm:px-6 lg:flex-row lg:items-center lg:justify-between">
                <div>
                  <p className="text-xs font-black tracking-[0.14em] text-blue-700">
                    {activePageMeta.eyebrow}
                  </p>
                  <p className="mt-1 text-sm text-slate-600">
                    {activePageMeta.description}
                  </p>
                </div>
                <span
                  className={`w-fit rounded-full px-3 py-2 text-xs font-bold ${
                    loadState === "ready" && agentRegistered && !agentStale
                      ? "bg-emerald-100 text-emerald-800"
                      : loadState === "error"
                        ? "bg-rose-100 text-rose-800"
                        : "bg-amber-100 text-amber-800"
                  }`}
                >
                  {loadState === "ready"
                    ? agentStale || agentRegistered === false ? "● 이전 수집 결과" : agentRegistered === null ? "● Agent 상태 확인 필요" : "● 최근 수집 결과"
                    : loadState === "error"
                      ? "● 연결 확인 필요"
                      : loadState === "unselected" ? "● 클러스터 선택 필요" : loadState === "empty" ? "● 수집 결과 없음" : "● 확인 중"}
                </span>
              </div>
            </div>

            <div className="mx-auto w-full max-w-[1440px] px-5 py-6 sm:px-6">
        <section aria-labelledby="cluster-summary-title">
          <div>
            <div>
              <h2 id="cluster-summary-title" className="text-xl font-bold">
                {agentClusterName ? `${agentClusterName} 현황` : "클러스터 현황"}
              </h2>
              <p className="mt-1 text-sm text-slate-500">
                {loadState === "ready" && observedAt
                  ? `마지막 확인: ${observedAt}`
                  : "등록된 클러스터의 Agent 수집 정보를 확인합니다."}
              </p>
              <p className="mt-1 text-xs leading-5 text-slate-500">
                전체 클러스터 기준이며, Kubernetes 시스템 리소스도 포함합니다.
              </p>
            </div>
          </div>

          {agentRegistered === false && <p className="mt-3 text-sm text-amber-700">Agent가 연결되지 않았습니다. 표시된 내용은 이전 수집 결과일 수 있습니다.</p>}
          {agentStale && <p className="mt-3 text-sm text-amber-700">현황 결과가 오래되었습니다. 서버 수신: {formatObservedAt(agentReceivedAt ?? undefined)}</p>}
          {loadState === "unselected" ? (
            <p className="mt-6 rounded-xl border border-blue-200 bg-blue-50 p-5 text-sm text-blue-900">아래 클러스터 목록에서 대시보드를 볼 클러스터를 선택해 주세요. 로그인 후 클러스터를 등록할 수 있습니다.</p>
          ) : loadState === "empty" ? (
            <p className="mt-6 rounded-xl border border-amber-200 bg-amber-50 p-5 text-sm text-amber-900">아직 Agent 현황 수집 결과가 없습니다. Agent 실행과 권한을 확인해 주세요.</p>
          ) : loadState === "error" ? (
            <div className="mt-6 rounded-xl border border-rose-200 bg-rose-50 p-5 text-rose-900">
              <p className="font-semibold">
                클러스터 정보를 불러오지 못했습니다.
              </p>
              <p className="mt-1 text-sm leading-6">
                로그인 상태와 클러스터 접근 권한, API 연결을 확인해 주세요.
              </p>
            </div>
          ) : (
            <div className="mt-6 grid gap-4 md:grid-cols-3">
              {cards.map((card) => (
                <article
                  key={card.label}
                  className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm"
                >
                  <p className="text-sm font-semibold text-slate-500">
                    {card.helper}
                  </p>
                  <p className="mt-2 text-xs font-medium uppercase tracking-wide text-blue-700">
                    {card.label}
                  </p>
                  <p className="mt-6 text-5xl font-bold tracking-tight text-slate-950">
                    {loadState === "loading" ? "-" : card.value ?? "-"}
                  </p>
                </article>
              ))}
            </div>
          )}
        </section>

            <ClusterRegistration currentWorkspace={agentTarget?.workspace} currentCluster={agentTarget?.cluster} onAgentRevoked={(workspace, cluster) => { if (agentTarget?.workspace === workspace && agentTarget.cluster === cluster) setReloadKey((key) => key + 1); }} />
            {homeSecurityStale && <p className="mt-4 text-sm text-amber-700">보안 점검 결과가 오래되었습니다. 서버 수신: {formatObservedAt(homeSecurityReceivedAt ?? undefined)}</p>}
            {homeSecurityState === "empty" && <p className="mt-4 text-sm text-amber-700">아직 Agent 보안 점검 결과가 없습니다.</p>}
            {homeSecurityState === "error" && <p className="mt-4 text-sm text-rose-700">보안 점검 결과를 불러오지 못했습니다. 로그인 상태와 접근 권한을 확인해 주세요.</p>}
            {(homeSecurityState === "ready" || homeSecurityState === "loading") && agentTarget && (
              <SecurityStatusGauge
                posture={homeSecurityPosture}
                isLoading={homeSecurityState === "loading"}
                securityHref={targetHref("/security")}
              />
            )}

            <section className="mt-6 grid gap-4 md:grid-cols-2" aria-label="주요 기능 바로가기">
              <a
                href={targetHref("/cluster-map")}
                className="group rounded-xl border border-slate-200 bg-white p-6 shadow-sm transition hover:-translate-y-0.5 hover:border-[#56a8ad] hover:shadow"
              >
                <p className="text-xs font-black tracking-[0.14em] text-[#17737b]">
                  RESOURCE EXPLORER
                </p>
                <h2 className="mt-2 text-xl font-bold text-slate-900">
                  클러스터 맵
                </h2>
                <p className="mt-2 text-sm leading-6 text-slate-600">
                  Namespace별 리소스와 Service, Pod, ServiceAccount의 연결을 탐색합니다.
                </p>
                <p className="mt-5 text-sm font-bold text-[#17737b] transition group-hover:translate-x-1">
                  맵 열기 →
                </p>
              </a>
              <a
                href={targetHref("/security")}
                className="group rounded-xl border border-slate-200 bg-white p-6 shadow-sm transition hover:-translate-y-0.5 hover:border-orange-400 hover:shadow"
              >
                <p className="text-xs font-black tracking-[0.14em] text-orange-600">
                  CONFIGURATION SCAN
                </p>
                <h2 className="mt-2 text-xl font-bold text-slate-900">
                  보안 설정 확인
                </h2>
                <p className="mt-2 text-sm leading-6 text-slate-600">
                  현재 설정의 위험 요소와 원인, 영향, 권장 조치를 표 중심으로 확인합니다.
                </p>
                <p className="mt-5 text-sm font-bold text-orange-600 transition group-hover:translate-x-1">
                  점검 결과 열기 →
                </p>
              </a>
            </section>
            </div>
          </section>
        )}

        {currentView === "cluster-map" && (
        <section
          className="flex h-[calc(100vh-8rem)] min-h-[720px] flex-col overflow-hidden bg-white"
          aria-labelledby="topology-title"
        >
          <div className="shrink-0 border-b border-slate-200 bg-white px-5 py-3 sm:px-6">
            <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
              <div>
                <p
                  id="topology-title"
                  className="text-xs font-black tracking-[0.14em] text-blue-700"
                >
                  RESOURCE TOPOLOGY
                </p>
                <p className="mt-1 text-sm text-slate-600">
                  {agentTarget ? `${agentClusterName ?? "등록한 클러스터"} · Agent 수집 결과입니다.` : "홈에서 클러스터를 선택해 주세요."} Service → Pod는 설정상 선택 관계이며 실제 트래픽 관측은 아닙니다.
                  {agentRegistered === false && <> · <strong className="text-amber-700">Agent 미연결 · 이전 결과</strong></>}
                  {agentTarget && agentStale && <> · <strong className="text-amber-700">오래된 결과 (서버 수신: {formatObservedAt(agentReceivedAt ?? undefined)})</strong></>}
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 text-xs font-bold">
                <span
                  className={`rounded-full px-3 py-2 ${
                    mapCounts.pods > 0 && runningPodCount === mapCounts.pods
                      ? "bg-emerald-100 text-emerald-800"
                      : "bg-amber-100 text-amber-800"
                  }`}
                >
                  ● {loadState === "ready" ? `${runningPodCount}/${mapCounts.pods}` : "-"} Pod Running
                </span>
                <span className="rounded-full bg-slate-100 px-3 py-2 text-slate-700">
                  {loadState === "ready" ? mapCounts.services : "-"} Service · {loadState === "ready" ? mapCounts.serviceAccounts : "-"} SA
                </span>
              </div>
            </div>
          </div>

          <div className="grid min-h-0 flex-1 lg:grid-cols-[248px_minmax(0,1fr)]">
            <aside className="border-b border-slate-200 bg-white px-4 py-5 text-slate-700 lg:border-b-0 lg:border-r">
              <div className="flex items-center gap-2 border-b border-slate-200 pb-4">
                <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-blue-100 text-sm font-black text-blue-700">
                  K
                </span>
                <div>
                  <p className="text-xs font-black tracking-[0.16em] text-slate-900">
                    KUBECOMPASS
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-500">
                    RESOURCE EXPLORER
                  </p>
                </div>
              </div>

              <label className="mt-5 block text-[10px] font-black tracking-[0.14em] text-slate-500">
                NAMESPACE
                <select
                  className="mt-2 w-full rounded-lg border border-slate-300 bg-slate-50 px-3 py-2 text-sm font-semibold text-slate-800 outline-none transition focus:border-blue-500 focus:bg-white"
                  value={selectedMapNamespace}
                  onChange={(event) => {
                    setSelectedMapNamespace(event.target.value);
                    setMapNodePositions({});
                  }}
                >
                  <option value="all">전체 Namespace</option>
                  {mapNamespaceNames.map((namespace) => (
                    <option key={namespace} value={namespace}>
                      {namespace}
                    </option>
                  ))}
                </select>
              </label>

              <div className="mt-6 border-t border-slate-200 pt-5">
                <p className="text-[10px] font-black tracking-[0.14em] text-slate-500">
                  RESOURCE FILTERS
                </p>
                <div className="mt-3 space-y-1">
                  {(
                    ["Service", "Pod", "ServiceAccount"] as const
                  ).map((kind) => {
                    const meta = topologyMeta[kind];
                    const count =
                      kind === "Service"
                        ? mapCounts.services
                        : kind === "Pod"
                          ? mapCounts.pods
                          : mapCounts.serviceAccounts;

                    return (
                      <div
                        key={kind}
                        className="flex items-center justify-between rounded-lg px-2 py-2 text-sm text-slate-700"
                      >
                        <span className="flex items-center gap-2">
                          <span className={`h-2 w-2 rounded-sm ${meta.badgeClassName}`} />
                          {meta.term}
                        </span>
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 text-xs font-bold text-slate-600">
                          {loadState === "ready" ? count : "-"}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>

              <div className="mt-6 border-t border-slate-200 pt-5 text-xs leading-5 text-slate-600">
                <p className="font-bold text-slate-900">관계 범례</p>
                <p className="mt-3 flex items-center gap-2">
                  <span className="h-0 w-7 border-t-2 border-blue-600" />
                  Service → Pod (선택자 일치)
                </p>
                <p className="mt-2 flex items-center gap-2">
                  <span className="h-0 w-7 border-t-2 border-dashed border-orange-500" />
                  Pod → ServiceAccount (계정 사용)
                </p>
              </div>
            </aside>

            <div className="flex min-h-0 min-w-0 flex-col bg-slate-50">
              <div className="grid shrink-0 border-b border-slate-200 bg-white sm:grid-cols-3">
                <div className="border-b border-slate-100 px-5 py-4 sm:border-b-0 sm:border-r">
                  <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                    APP HEALTH
                  </p>
                  <p className="mt-1 text-lg font-bold text-emerald-600">
                    {loadState !== "ready" ? "확인 불가" : mapCounts.pods > 0 && runningPodCount === mapCounts.pods ? "Pod 실행 중" : "상태 확인 필요"}
                  </p>
                  <p className="mt-1 text-xs text-slate-500">
                    Pod의 Running 상태 기준입니다.
                  </p>
                </div>
                <div className="border-b border-slate-100 px-5 py-4 sm:border-b-0 sm:border-r">
                  <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                    MAP SCOPE
                  </p>
                  <p className="mt-1 truncate text-lg font-bold text-blue-700">
                    {selectedMapNamespace === "all"
                      ? "All Namespaces"
                      : selectedMapNamespace}
                  </p>
                  <p className="mt-1 text-xs text-slate-500">
                    Namespace {loadState === "ready" ? mapCounts.namespaces : "-"}개 표시 중
                  </p>
                </div>
                <div className="px-5 py-4">
                  <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                    LAST OBSERVED
                  </p>
                  <p className="mt-1 text-lg font-bold text-slate-800">
                    {formatObservedAt(mapTopology?.observedAt) ?? "확인 중"}
                  </p>
                  <p className="mt-1 text-xs text-slate-500">
                    읽기 전용으로 수집한 현재 상태
                  </p>
                </div>
              </div>

              <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 py-3 text-xs font-semibold text-slate-600">
                <div className="flex items-center gap-2">
                  <span className="rounded border border-slate-200 bg-slate-50 px-2 py-1 text-blue-700">
                    MAP VIEW
                  </span>
                  <span className="ml-1">리소스 카드는 드래그해 배치를 바꾸고, 빈 공간은 드래그해 이동합니다.</span>
                </div>
                <div className="flex items-center gap-2" role="group" aria-label="간선 모양">
                  <span className="text-slate-500">간선 모양</span>
                  {([
                    ["straight", "직선"],
                    ["default", "곡선"],
                  ] as const).map(([shape, label]) => (
                    <button
                      key={shape}
                      type="button"
                      aria-pressed={mapEdgeShape === shape}
                      onClick={() => setMapEdgeShape(shape)}
                      className={`rounded border px-3 py-1.5 transition focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-600 ${
                        mapEdgeShape === shape
                          ? "border-blue-600 bg-blue-600 text-white"
                          : "border-slate-300 bg-white text-slate-600 hover:bg-slate-50"
                      }`}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="min-h-0 flex-1 overflow-hidden">
                {loadState === "error" ? (
                  <div className="flex h-full items-center justify-center p-6 text-center text-sm leading-6 text-rose-700">
                    클러스터 맵을 불러오지 못했습니다. 로그인과 클러스터 접근 권한을 확인한 뒤 새로고침해 주세요.
                  </div>
                ) : loadState === "loading" ? (
                  <div className="flex h-full items-center justify-center text-sm font-medium text-slate-500">
                    지도를 만드는 중입니다.
                  </div>
                ) : loadState === "unselected" ? (
                  <div className="flex h-full items-center justify-center p-6 text-center text-sm text-slate-500">홈에서 조회할 클러스터를 선택해 주세요.</div>
                ) : loadState === "empty" ? (
                  <div className="flex h-full items-center justify-center p-6 text-center text-sm text-slate-500">Agent가 아직 클러스터 맵을 전송하지 않았습니다. Agent 실행 상태와 권한을 확인해 주세요.</div>
                ) : graphNodes.length === 0 ? (
                  <div className="flex h-full items-center justify-center text-center text-sm leading-6 text-slate-500">
                    표시할 애플리케이션 리소스가 없습니다. <br />
                    <code>kubecompass-demo</code> 리소스를 적용하면 연결 관계를 바로
                    확인할 수 있습니다.
                  </div>
                ) : (
                  <ReactFlow
                    key={`${mapTopology?.observedAt}-${selectedMapNamespace}`}
                    nodes={draggableGraphNodes}
                    edges={graphEdges}
                    nodeTypes={nodeTypes}
                    onNodesChange={onMapNodesChange}
                    fitView
                    fitViewOptions={{ padding: 0.18 }}
                    nodesDraggable
                    nodesConnectable={false}
                    elementsSelectable={false}
                    proOptions={{ hideAttribution: true }}
                  >
                    <Background color="#d6dce4" gap={18} size={1} />
                    <Controls showInteractive={false} />
                  </ReactFlow>
                )}
              </div>
            </div>
          </div>
        </section>
        )}

        {currentView === "security" && (
          <section
            className="min-h-[calc(100vh-8rem)] bg-slate-50"
            aria-labelledby="security-title"
          >
            <div className="border-b border-slate-200 bg-white">
              <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3 px-5 py-4 sm:px-6 lg:flex-row lg:items-center lg:justify-between">
                <div>
                  <p
                    id="security-title"
                    className="text-xs font-black tracking-[0.14em] text-blue-700"
                  >
                    {activePageMeta.eyebrow}
                  </p>
                  <p className="mt-1 text-sm text-slate-600">
                    {agentTarget ? `${agentClusterName ?? "등록한 클러스터"} · Agent가 수집한 보안 설정 결과입니다.` : "홈에서 클러스터를 선택해 주세요."}
                    {agentRegistered === false && <> · <strong className="text-amber-700">Agent 미연결 · 이전 결과</strong></>}
                    {agentTarget && agentStale && <> · <strong className="text-amber-700">오래된 결과 (서버 수신: {formatObservedAt(agentReceivedAt ?? undefined)})</strong></>}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-xs font-semibold text-slate-600">
                  <span className="rounded border border-blue-200 bg-blue-50 px-2.5 py-1.5 text-blue-700">
                    READ ONLY
                  </span>
                  <span className="rounded border border-slate-200 bg-slate-50 px-2.5 py-1.5">
                    마지막 확인: {formatObservedAt(securityReport?.observedAt) ?? "확인 중"}
                  </span>
                </div>
              </div>
            </div>

            <div className="mx-auto w-full max-w-[1440px] px-5 py-6 sm:px-6">
            <div className="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between">
              <div>
                <p className="text-sm font-semibold text-slate-700">
                  Summary of configuration risks
                </p>
                <p className="mt-1 text-sm leading-6 text-slate-500">
                  Kubernetes Pod Security Standards, RBAC Good Practices, AWS EKS
                  Best Practices를 근거로 설정을 읽기 전용으로 점검합니다. CVSS는
                  CVE 기반 취약점에만 표시하며 구성 위험에는 임의 점수를 붙이지 않습니다. {" "}
                  <a
                    href="https://www.first.org/cvss/v4.0/specification-document"
                    target="_blank"
                    rel="noreferrer"
                    className="font-semibold text-blue-700 underline underline-offset-2"
                  >
                    FIRST CVSS v4.0 기준 보기
                  </a>
                </p>
              </div>
              <label className="block text-xs font-bold uppercase tracking-wide text-slate-500">
                Namespace
                <select
                  className="ml-2 rounded border border-slate-300 bg-white px-3 py-2 text-sm font-semibold normal-case text-slate-800 outline-none transition focus:border-blue-500"
                  value={selectedSecurityNamespace}
                  onChange={(event) => {
                    setSelectedSecurityNamespace(event.target.value);
                    setSelectedIssueID(null);
                  }}
                >
                  <option value="">전체 Namespace</option>
                  {securityNamespaceNames.map((namespace) => (
                    <option key={namespace} value={namespace}>
                      {namespace}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            <div className="mt-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
              {securityMetrics.map((metric) => {
                const isActive =
                  metric.filter !== null && issueFilter === metric.filter;

                return (
                  <button
                    key={metric.label}
                    type="button"
                    disabled={metric.filter === null}
                    onClick={() => {
                      if (metric.filter) {
                        setIssueFilter(metric.filter);
                        setSelectedIssueID(null);
                      }
                    }}
                    className={`min-h-36 rounded border bg-white p-4 text-left shadow-sm transition ${
                      metric.filter === null
                        ? "cursor-default"
                        : "hover:-translate-y-0.5 hover:border-slate-400 hover:shadow"
                    } ${
                      isActive
                        ? "border-blue-500 ring-2 ring-blue-100"
                        : "border-slate-200"
                    }`}
                  >
                    <p className="text-sm font-black tracking-wide text-slate-700">
                      {metric.label}
                    </p>
                    <p
                      className={`mt-6 text-5xl font-light tracking-tight ${metric.valueClassName}`}
                    >
                      {loadState === "ready" ? metric.value : "-"}
                    </p>
                    <p className="mt-2 text-xs text-slate-500">{metric.helper}</p>
                  </button>
                );
              })}
            </div>

            <div className="mt-6 grid gap-4 xl:grid-cols-[minmax(340px,0.85fr)_minmax(0,1.4fr)]">
              <aside className="kube-finding-panel flex min-h-[620px] flex-col overflow-hidden rounded-lg border border-slate-200 bg-white xl:h-[650px]">
                <div className="border-b border-slate-200 px-4 py-4">
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <p className="text-sm font-bold text-slate-900">
                        Configuration findings
                      </p>
                      <p className="mt-1 text-xs text-slate-500">
                        {loadState === "ready" ? filteredIssues.length : "-"}개 항목 · 선택하면 오른쪽에서 바로 확인합니다.
                      </p>
                    </div>
                    <span className="rounded bg-slate-100 px-2 py-1 text-xs font-bold text-slate-600">
                      목록
                    </span>
                  </div>
                  <div
                    className="mt-4 flex flex-wrap gap-1.5"
                    aria-label="보안 이슈 위험도 필터"
                  >
                    {(["all", "critical", "high", "medium", "low"] as const).map(
                      (filter) => {
                        const isActive = issueFilter === filter;
                        const label =
                          filter === "all"
                            ? "ALL"
                            : filter.toUpperCase();

                        return (
                          <button
                            key={filter}
                            type="button"
                            className={`rounded border px-2.5 py-1.5 text-xs font-bold transition ${
                              isActive
                                ? "border-blue-600 bg-blue-600 text-white"
                                : "border-slate-300 bg-white text-slate-600 hover:border-blue-400 hover:text-blue-700"
                            }`}
                            onClick={() => {
                              setIssueFilter(filter);
                              setSelectedIssueID(null);
                            }}
                          >
                            {label}
                          </button>
                        );
                      },
                    )}
                  </div>
                </div>

                <div className="min-h-0 flex-1 overflow-y-auto p-2">
                  {loadState === "loading" ? (
                    <p className="p-4 text-sm text-slate-500">
                      보안 설정을 확인하는 중입니다.
                    </p>
                  ) : loadState === "error" ? (
                    <p className="p-4 text-sm leading-6 text-rose-700">
                      보안 결과를 불러오지 못했습니다. 연결을 확인한 뒤 새로고침해 주세요.
                    </p>
                  ) : loadState === "unselected" ? (
                    <p className="p-4 text-sm leading-6 text-slate-500">홈에서 조회할 클러스터를 선택해 주세요.</p>
                  ) : loadState === "empty" ? (
                    <p className="p-4 text-sm leading-6 text-slate-500">Agent가 아직 보안 점검 결과를 전송하지 않았습니다. Agent 실행 상태와 권한을 확인해 주세요.</p>
                  ) : filteredIssues.length === 0 ? (
                    <p className="p-4 text-sm leading-6 text-slate-500">
                      현재 선택한 범위와 위험도에서는 확인할 이슈가 없습니다.
                    </p>
                  ) : (
                    <div className="space-y-2">
                      {filteredIssues.map((issue) => {
                        const severity = severityMeta[issue.severity];
                        const isSelected = selectedIssue?.id === issue.id;

                        return (
                          <button
                            key={issue.id}
                            type="button"
                            aria-pressed={isSelected}
                            onClick={() => setSelectedIssueID(issue.id)}
                            className={`w-full rounded-lg border p-3 text-left outline-none transition ${
                              isSelected
                                ? "border-blue-500 bg-blue-50 shadow-sm ring-1 ring-blue-100"
                                : "border-slate-200 bg-white hover:border-blue-300 hover:bg-slate-50"
                            }`}
                          >
                            <div className="flex items-start justify-between gap-3">
                              <span
                                className={`rounded px-2 py-1 text-[10px] font-black uppercase ${severity.className}`}
                              >
                                {issue.severity}
                              </span>
                              <span className="font-mono text-[10px] text-slate-400">
                                {issue.ruleId}
                              </span>
                            </div>
                            <p className="mt-3 text-sm font-bold leading-5 text-slate-900">
                              {issue.title}
                            </p>
                            <p className="mt-1 text-xs font-medium text-slate-600">
                              {issue.resource.kind} · {issue.resource.kind === "Namespace" ? issue.resource.name : `${issue.resource.namespace || "클러스터 범위"} / ${issue.resource.name}`}
                            </p>
                            <p className="mt-2 text-xs leading-5 text-slate-500">
                              {issue.summary}
                            </p>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>
              </aside>

              <section className="kube-finding-panel min-h-[620px] overflow-hidden rounded-lg border border-slate-200 bg-white xl:h-[650px]">
                {selectedIssue ? (
                  <div className="h-full overflow-y-auto p-5 sm:p-6">
                    <div className="flex flex-col gap-3 border-b border-slate-200 pb-5 sm:flex-row sm:items-start sm:justify-between">
                      <div>
                        <p className="text-xs font-black tracking-[0.12em] text-blue-700">
                          SELECTED FINDING
                        </p>
                        <h3 className="mt-1 text-xl font-bold text-slate-900">
                          {selectedIssue.title}
                        </h3>
                        <p className="mt-2 text-sm text-slate-600">
                          {resourceLabel(selectedIssue)}
                        </p>
                      </div>
                      <span
                        className={`w-fit rounded px-2.5 py-1 text-xs font-bold uppercase ${severityMeta[selectedIssue.severity].className}`}
                      >
                        {selectedIssue.severity}
                      </span>
                    </div>

                    <div className="mt-5 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
                      <div className="rounded-lg bg-slate-50 p-3">
                        <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                          RESOURCE
                        </p>
                        <p className="mt-1 text-sm font-bold text-slate-900">
                          {selectedIssue.resource.kind} · {selectedIssue.resource.name}
                        </p>
                        <p className="mt-1 text-xs text-slate-500">
                          Namespace: {issueNamespace(selectedIssue) || "클러스터 범위"}
                        </p>
                      </div>
                      <div className="rounded-lg bg-slate-50 p-3">
                        <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                          POLICY ID
                        </p>
                        <p className="mt-1 font-mono text-sm font-bold text-slate-900">
                          {selectedIssue.ruleId}
                        </p>
                        <p className="mt-1 text-xs text-slate-500">
                          읽기 전용 설정 점검 규칙
                        </p>
                      </div>
                      <div className="rounded-lg bg-slate-50 p-3">
                        <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                          ASSESSMENT
                        </p>
                        <p className="mt-1 text-sm font-bold text-slate-900">
                          {selectedIssue.assessment}
                        </p>
                        <p className="mt-1 text-xs text-slate-500">
                          {selectedIssue.category}
                        </p>
                      </div>
                      <div className="rounded-lg bg-slate-50 p-3">
                        <p className="text-[10px] font-black tracking-[0.12em] text-slate-500">
                          CVSS
                        </p>
                        <p className="mt-1 text-sm font-bold leading-5 text-slate-900">
                          {selectedIssue.cvss}
                        </p>
                      </div>
                    </div>

                    <div className="mt-5 rounded-lg border border-blue-100 bg-blue-50/60 p-4">
                      <p className="text-[10px] font-black tracking-[0.12em] text-blue-800">
                        STANDARDS &amp; GUIDANCE
                      </p>
                      <p className="mt-1 text-sm font-bold text-slate-900">
                        이 항목의 기준과 근거
                      </p>
                      <ul className="mt-3 space-y-2">
                        {selectedIssue.references.map((reference) => (
                          <li key={`${reference.framework}-${reference.url}`}>
                            <a
                              href={reference.url}
                              target="_blank"
                              rel="noreferrer"
                              className="block rounded border border-blue-100 bg-white px-3 py-2 text-sm transition hover:border-blue-300 hover:text-blue-800"
                            >
                              <span className="font-bold">{reference.framework}</span>
                              <span className="ml-2 text-slate-600">{reference.control}</span>
                            </a>
                          </li>
                        ))}
                      </ul>
                    </div>

                    <div className="mt-5 grid gap-5 text-sm leading-6 text-slate-700 md:grid-cols-3">
                      <div>
                        <p className="font-bold text-slate-950">원인</p>
                        <p className="mt-1">{selectedIssue.cause}</p>
                      </div>
                      <div>
                        <p className="font-bold text-slate-950">영향</p>
                        <p className="mt-1">{selectedIssue.impact}</p>
                      </div>
                      <div>
                        <p className="font-bold text-slate-950">권장 조치</p>
                        <p className="mt-1">{selectedIssue.recommendation}</p>
                      </div>
                    </div>

                    <div className="mt-6">
                      <div className="flex items-center justify-between gap-3">
                        <p className="text-sm font-bold text-slate-900">
                          수정 예시 YAML
                        </p>
                        <span className="text-xs text-slate-500">
                          복사 전 환경에 맞게 값을 확인하세요.
                        </span>
                      </div>
                      <pre className="mt-3 overflow-x-auto rounded-lg bg-slate-950 p-4 text-xs leading-5 text-slate-100">
                        <code>{selectedIssue.exampleYaml}</code>
                      </pre>
                    </div>
                  </div>
                ) : (
                  <div className="flex h-full items-center justify-center p-8 text-center text-sm leading-6 text-slate-500">
                    왼쪽 목록에서 확인할 보안 항목을 선택하세요.
                  </div>
                )}
              </section>
            </div>
            </div>
          </section>
        )}
      </div>
    </main>
  );
}
