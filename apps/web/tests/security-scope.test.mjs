import assert from "node:assert/strict";
import test from "node:test";
import { filterByNamespace, issueNamespaces } from "../src/lib/security-scope.ts";

const issues = [
  { id: "namespace-only", resource: { kind: "Namespace", name: "kubecompass-system", namespace: "" } },
  { id: "default-policy", resource: { kind: "Namespace", name: "default", namespace: "" } },
  { id: "default-pod", resource: { kind: "Pod", name: "web", namespace: "default" } },
  { id: "named-all", resource: { kind: "Namespace", name: "all", namespace: "" } },
  { id: "cluster-role", resource: { kind: "ClusterRole", name: "admin", namespace: "" } },
];

test("namespace choices include Namespace resources and exclude cluster-wide resources", () => {
  assert.deepEqual(issueNamespaces(issues), ["all", "default", "kubecompass-system"]);
});

test("filter includes both Namespace and its namespaced resources", () => {
  assert.deepEqual(filterByNamespace(issues, "default").map((issue) => issue.id), ["default-policy", "default-pod"]);
  assert.deepEqual(filterByNamespace(issues, "kubecompass-system").map((issue) => issue.id), ["namespace-only"]);
});

test("all-namespace scope and a namespace named all are distinct", () => {
  assert.equal(filterByNamespace(issues, "").length, issues.length);
  assert.deepEqual(filterByNamespace(issues, "all").map((issue) => issue.id), ["named-all"]);
});
