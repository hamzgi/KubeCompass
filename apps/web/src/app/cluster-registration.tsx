"use client";

import { useEffect, useState, type FormEvent } from "react";

type Workspace = { id: string; name: string; role: string };
type Cluster = { id: string; name: string; createdAt: string; agentRegistered: boolean; lastSeenAt: string | null };
type AgentSummary = { namespaces: number; pods: number; services: number; observedAt: string; receivedAt: string };

export default function ClusterRegistration({ currentWorkspace, currentCluster, onAgentRevoked }: { currentWorkspace?: string; currentCluster?: string; onAgentRevoked: (workspace: string, cluster: string) => void }) {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [selected, setSelected] = useState("");
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [name, setName] = useState("");
  const [loading, setLoading] = useState(false);
  const [listReady, setListReady] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [token, setToken] = useState<{ clusterId: string; value: string; expiresAt: string } | null>(null);
  const [tokenBusy, setTokenBusy] = useState("");
  const [copyStatus, setCopyStatus] = useState("");
  const [listVersion, setListVersion] = useState(0);
  const [viewCluster, setViewCluster] = useState("");
  const [summary, setSummary] = useState<AgentSummary | null>(null);
  const [summaryState, setSummaryState] = useState<"idle" | "loading" | "ready" | "error">("idle");
  const [stale, setStale] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const response = await fetch("/api/auth/session", { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error();
        const session: { authenticated: boolean } = await response.json();
        if (!session.authenticated) return;
        const list = await fetch("/api/v1/workspaces", { cache: "no-store", signal: controller.signal });
        if (!list.ok) throw new Error();
        const data: { workspaces: Workspace[] } = await list.json();
        setWorkspaces(data.workspaces);
        setSelected(data.workspaces.find((workspace) => workspace.id === currentWorkspace)?.id ?? data.workspaces[0]?.id ?? "");
      } catch {
        if (!controller.signal.aborted) setError("Workspace를 불러오지 못했습니다.");
      }
    }
    void load();
    return () => controller.abort();
  }, [currentWorkspace]);

  useEffect(() => {
    if (!selected) return;
    const controller = new AbortController();
    async function load() {
      setLoading(true);
      setListReady(false);
      setToken(null);
      setError("");
      setClusters([]);
      try {
        const response = await fetch(`/api/v1/workspaces/${selected}/clusters`, { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error();
        const data: { clusters: Cluster[] } = await response.json();
        setClusters(data.clusters);
        setListReady(true);
      } catch {
        if (!controller.signal.aborted) setError("클러스터 목록을 불러오지 못했습니다. API가 최신 버전인지 확인해 주세요.");
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [selected, listVersion]);

  useEffect(() => {
    if (!selected || !viewCluster) return;
    const controller = new AbortController();
    async function load() {
      setSummaryState("loading");
      setSummary(null);
      try {
        const response = await fetch(`/api/v1/workspaces/${selected}/clusters/${viewCluster}/summary`, { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error();
        const data: { summary: AgentSummary | null; stale: boolean } = await response.json();
        setSummary(data.summary);
        setStale(data.stale);
        setSummaryState("ready");
      } catch {
        if (!controller.signal.aborted) setSummaryState("error");
      }
    }
    void load();
    return () => controller.abort();
  }, [selected, viewCluster, listVersion]);

  async function register(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selected || !name.trim() || saving || !listReady) return;
    setSaving(true);
    setError("");
    try {
      const response = await fetch(`/api/v1/workspaces/${selected}/clusters`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: name.trim() }),
      });
      if (response.status === 409) throw new Error("같은 이름의 클러스터가 이미 있습니다.");
      if (!response.ok) throw new Error("클러스터를 등록하지 못했습니다. 로그인 상태와 권한을 확인해 주세요.");
      const result: { cluster: Cluster } = await response.json();
      setClusters((current) => [...current, result.cluster]);
      setName("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "클러스터를 등록하지 못했습니다.");
    } finally {
      setSaving(false);
    }
  }

  async function issueToken(clusterId: string) {
    setTokenBusy(clusterId);
    setError("");
    setToken(null);
    setCopyStatus("");
    try {
      const response = await fetch(`/api/v1/workspaces/${selected}/clusters/${clusterId}/registration-token`, { method: "POST" });
      if (!response.ok) throw new Error("등록 토큰을 발급하지 못했습니다. 권한과 API 상태를 확인해 주세요.");
      const data: { registrationToken: string; expiresAt: string } = await response.json();
      setToken({ clusterId, value: data.registrationToken, expiresAt: data.expiresAt });
    } catch (err) {
      setError(err instanceof Error ? err.message : "토큰을 발급하지 못했습니다.");
    } finally { setTokenBusy(""); }
  }

  async function revokeAgent(clusterId: string) {
    if (!window.confirm("Agent 자격 증명과 아직 사용하지 않은 등록 토큰을 폐기할까요? 기존 Agent는 더 이상 통신할 수 없습니다.")) return;
    setTokenBusy(clusterId);
    setError("");
    try {
      const response = await fetch(`/api/v1/workspaces/${selected}/clusters/${clusterId}/revoke-agent`, { method: "POST" });
      if (!response.ok) throw new Error("Agent 자격 증명을 폐기하지 못했습니다.");
      setClusters((current) => current.map((cluster) => cluster.id === clusterId ? { ...cluster, agentRegistered: false, lastSeenAt: null } : cluster));
      setToken((current) => current?.clusterId === clusterId ? null : current);
      onAgentRevoked(selected, clusterId);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Agent 자격 증명을 폐기하지 못했습니다.");
    } finally { setTokenBusy(""); }
  }

  if (!workspaces.length && !error) return null;
  const canRegister = workspaces.find((workspace) => workspace.id === selected)?.role !== "viewer";
  return (
    <section className="mt-6 rounded-xl border border-slate-200 bg-white p-6 shadow-sm" aria-labelledby="registered-clusters-title">
      <h2 id="registered-clusters-title" className="text-xl font-bold">내 클러스터 등록</h2>
      <p className="mt-2 text-sm text-slate-600">클러스터를 선택하면 홈, 맵과 보안 점검에 해당 Agent의 수집 결과가 표시됩니다.</p>
      {workspaces.length > 0 && <>
        <label className="mt-4 block text-sm font-semibold" htmlFor="cluster-workspace">Workspace</label>
        <select id="cluster-workspace" value={selected} onChange={(event) => { setViewCluster(""); setSummary(null); setSummaryState("idle"); setSelected(event.target.value); }} disabled={saving || Boolean(tokenBusy)} className="mt-1 rounded border border-slate-300 px-3 py-2 text-sm">
          {workspaces.map((workspace) => <option key={workspace.id} value={workspace.id}>{workspace.name}</option>)}
        </select>
        <button type="button" disabled={saving || Boolean(tokenBusy)} onClick={() => setListVersion((version) => version + 1)} className="ml-2 rounded border border-slate-300 px-3 py-2 text-sm disabled:opacity-50">목록 새로고침</button>
        {canRegister && <form onSubmit={register} className="mt-4 flex flex-wrap items-end gap-2">
          <div><label className="block text-sm font-semibold" htmlFor="cluster-name">클러스터 이름</label><input id="cluster-name" value={name} onChange={(event) => setName(event.target.value)} maxLength={200} required placeholder="예: 내 Minikube" className="mt-1 rounded border border-slate-300 px-3 py-2 text-sm" /></div>
          <button type="submit" disabled={saving || !name.trim() || !listReady} className="rounded bg-blue-700 px-4 py-2 text-sm font-semibold text-white disabled:opacity-50">{saving ? "저장 중" : "등록"}</button>
        </form>}
        {loading ? <p className="mt-4 text-sm text-slate-500">목록을 불러오는 중입니다.</p> : clusters.length ? <ul className="mt-4 divide-y divide-slate-100">{clusters.map((cluster) => <li key={cluster.id} className="py-3 text-sm">
          <div className="flex flex-wrap items-center justify-between gap-2"><div><span className="font-semibold">{cluster.name}</span><span className="ml-2 text-slate-500">{cluster.agentRegistered ? (cluster.lastSeenAt ? `Agent 등록됨 · 마지막 신호 ${new Date(cluster.lastSeenAt).toLocaleString("ko-KR")}` : "Agent 등록됨 · 신호 없음") : "이름만 등록됨 · Agent 미연결"}</span></div>
          <div className="flex flex-wrap gap-2"><a href={`/?workspace=${encodeURIComponent(selected)}&cluster=${encodeURIComponent(cluster.id)}`} aria-current={currentWorkspace === selected && currentCluster === cluster.id ? "true" : undefined} className="rounded border border-blue-600 bg-blue-50 px-3 py-1.5 font-semibold text-blue-700">{currentWorkspace === selected && currentCluster === cluster.id ? "선택됨" : "대시보드 선택"}</a><button type="button" onClick={() => { setViewCluster(cluster.id); if (viewCluster === cluster.id) setListVersion((version) => version + 1); }} className="rounded border border-blue-300 px-3 py-1.5 text-blue-700">수집 현황 보기</button><a href={`/cluster-map?workspace=${encodeURIComponent(selected)}&cluster=${encodeURIComponent(cluster.id)}`} className="rounded border border-blue-300 px-3 py-1.5 text-blue-700">Agent 맵</a><a href={`/security?workspace=${encodeURIComponent(selected)}&cluster=${encodeURIComponent(cluster.id)}`} className="rounded border border-blue-300 px-3 py-1.5 text-blue-700">Agent 보안 점검</a>{canRegister && <><button type="button" disabled={Boolean(tokenBusy)} onClick={() => void issueToken(cluster.id)} className="rounded border border-blue-300 px-3 py-1.5 text-blue-700 disabled:opacity-50">등록 토큰 발급</button><button type="button" disabled={Boolean(tokenBusy)} onClick={() => void revokeAgent(cluster.id)} className="rounded border border-slate-300 px-3 py-1.5 disabled:opacity-50">Agent 인증 폐기</button></>}</div></div>
          {token?.clusterId === cluster.id && <div className="mt-3 rounded border border-amber-200 bg-amber-50 p-3"><p className="font-semibold text-amber-900">등록 토큰 · {new Date(token.expiresAt).toLocaleString("ko-KR")}까지 · 1회 사용</p><p className="mt-1 text-amber-900">비밀번호처럼 보관하세요. 다시 표시되지 않으며, 새 토큰 발급 시 이전 미사용 토큰은 폐기됩니다. 로컬 Agent 또는 Helm 설치 안내를 확인하세요.</p><code className="mt-2 block break-all select-all">{token.value}</code><button type="button" onClick={() => { void navigator.clipboard.writeText(token.value).then(() => setCopyStatus("복사했습니다.")).catch(() => setCopyStatus("복사하지 못했습니다. 직접 선택해 복사해 주세요.")); }} className="mt-2 rounded border border-slate-300 bg-white px-3 py-1">복사</button><button type="button" onClick={() => { setToken(null); setCopyStatus(""); }} className="ml-2 rounded border border-slate-300 bg-white px-3 py-1">닫기</button>{copyStatus && <span role="status" className="ml-2">{copyStatus}</span>}</div>}
        </li>)}</ul> : !error && <p className="mt-4 text-sm text-slate-500">등록된 클러스터가 없습니다.</p>}
        {viewCluster && <div className="mt-4 rounded-lg border border-blue-200 bg-blue-50 p-4" aria-live="polite">
          <h3 className="font-semibold">Agent 수집 현황 · {clusters.find((cluster) => cluster.id === viewCluster)?.name ?? "선택된 클러스터"}</h3>
          {summaryState === "loading" && <p className="mt-2 text-sm">결과를 불러오는 중입니다.</p>}
          {summaryState === "error" && <p className="mt-2 text-sm text-red-700">수집 결과를 불러오지 못했습니다. API 연결과 권한을 확인해 주세요.</p>}
          {summaryState === "ready" && !summary && <p className="mt-2 text-sm">아직 수집 결과가 없습니다. Agent 등록과 Kubernetes 읽기 권한을 확인해 주세요.</p>}
          {summaryState === "ready" && summary && <><p className="mt-2 text-sm">Namespace {summary.namespaces} · Pod {summary.pods} · Service {summary.services}</p><p className="mt-1 text-xs text-slate-600">서버 수신: {new Date(summary.receivedAt).toLocaleString("ko-KR")} · Agent 수집: {new Date(summary.observedAt).toLocaleString("ko-KR")}</p>{stale && <p className="mt-2 text-sm text-amber-800">마지막 수집 결과가 2분 이상 지났습니다. Agent와 수집 권한을 확인해 주세요.</p>}{!clusters.find((cluster) => cluster.id === viewCluster)?.agentRegistered && <p className="mt-2 text-sm text-amber-800">Agent 인증이 폐기된 클러스터의 이전 결과입니다.</p>}</>}
        </div>}
      </>}
      {error && <p role="alert" className="mt-3 text-sm text-red-700">{error}</p>}
    </section>
  );
}
