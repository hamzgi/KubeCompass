type ScopedIssue = {
  resource: { kind: string; name: string; namespace?: string };
};

// Namespace resources are cluster-scoped, so their own name is their scope.
export function issueNamespace(issue: ScopedIssue): string {
  return issue.resource.kind === "Namespace"
    ? issue.resource.name
    : (issue.resource.namespace ?? "");
}

export function issueNamespaces(issues: ScopedIssue[]): string[] {
  return [...new Set(issues.map(issueNamespace).filter(Boolean))].sort((a, b) =>
    a.localeCompare(b),
  );
}

export function filterByNamespace<T extends ScopedIssue>(issues: T[], namespace: string): T[] {
  return namespace === "" ? issues : issues.filter((issue) => issueNamespace(issue) === namespace);
}
