"use client";

import { useEffect, useState } from "react";

type Session = { enabled: boolean; authenticated: boolean; user?: { displayName: string } };
type Workspace = { id: string; name: string; role: string };

export default function AuthControls() {
  const [session, setSession] = useState<Session | null>(null);
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [workspaceLoaded, setWorkspaceLoaded] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const response = await fetch("/api/auth/session", { signal: controller.signal, cache: "no-store" });
        if (!response.ok) throw new Error();
        const data: Session = await response.json();
        setSession(data);
        if (data.authenticated) {
          const workspaceResponse = await fetch("/api/v1/workspaces", { signal: controller.signal, cache: "no-store" });
          if (!workspaceResponse.ok) throw new Error();
          const result: { workspaces: Workspace[] } = await workspaceResponse.json();
          setWorkspaces(result.workspaces);
          setWorkspaceLoaded(true);
        }
      } catch {
        if (!controller.signal.aborted) setError("로그인 정보를 확인하지 못했습니다.");
      }
    }
    void load();
    return () => controller.abort();
  }, []);

  async function logout() {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/auth/logout", { method: "POST" });
      if (!response.ok) throw new Error();
      setSession({ enabled: true, authenticated: false });
      setWorkspaces([]);
      setWorkspaceLoaded(false);
      window.location.reload();
    } catch {
      setError("로그아웃하지 못했습니다. 다시 시도해 주세요.");
    } finally {
      setBusy(false);
    }
  }

  if (error && !session?.authenticated) return <span role="alert" className="text-xs text-red-700">{error}</span>;
  if (!session) return null;
  if (!session.enabled) return <span className="text-xs text-slate-600">로컬 개발 모드</span>;
  if (!session.authenticated) {
    return <a href="/api/auth/github" className="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-semibold text-slate-700 hover:text-blue-700">GitHub 로그인</a>;
  }
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-slate-700">
      <span>{session.user?.displayName} · {workspaceLoaded ? (workspaces.length ? workspaces.map((workspace) => workspace.name).join(", ") : "Workspace 없음") : "Workspace 확인 중"}</span>
      <span className="text-slate-500" title="현재 대시보드는 로그인 계정과 별개로 로컬 kubeconfig의 클러스터를 표시합니다.">로컬 클러스터</span>
      {error && <span role="alert" className="text-red-700">{error}</span>}
      <button className="rounded-md border border-slate-300 px-3 py-1.5 font-semibold hover:text-blue-700 disabled:opacity-60" disabled={busy} onClick={logout}>로그아웃</button>
    </div>
  );
}
