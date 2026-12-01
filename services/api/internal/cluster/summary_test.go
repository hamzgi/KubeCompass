package cluster

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestSummaryCountsAndFailure(t *testing.T) {
	fakeClient := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}}, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "default"}}, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "svc", Namespace: "default"}})
	client := NewClientWithClientset(fakeClient)
	summary, err := client.Summary(context.Background())
	if err != nil || summary.Namespaces != 1 || summary.Pods != 1 || summary.Services != 1 || summary.ObservedAt.IsZero() {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	fakeClient.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, errors.New("forbidden") })
	if _, err := client.Summary(context.Background()); err == nil {
		t.Fatal("permission failure returned a successful summary")
	}
}
