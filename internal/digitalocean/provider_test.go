/*
Copyright 2017 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package digitalocean

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/digitalocean/godo"
	"github.com/google/go-cmp/cmp"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	"sigs.k8s.io/external-dns/provider"
)

type mockDigitalOceanClient struct {
	listCalls int

	mu           sync.Mutex
	recordsCalls int
}

func (m *mockDigitalOceanClient) RecordsByName(context.Context, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanClient) RecordsByTypeAndName(context.Context, string, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanClient) RecordsByType(context.Context, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanClient) List(ctx context.Context, opt *godo.ListOptions) ([]godo.Domain, *godo.Response, error) {
	m.listCalls++
	if m.listCalls > fakeMaxCalls {
		return nil, nil, fmt.Errorf("more than %d List calls", fakeMaxCalls)
	}
	if opt == nil || opt.Page == 0 {
		return []godo.Domain{{Name: "foo.com"}, {Name: "example.com"}}, &godo.Response{
			Links: &godo.Links{
				Pages: &godo.Pages{
					Next: "http://example.com/v2/domains/?page=2",
					Last: "http://example.com/v2/domains/?page=2",
				},
			},
		}, nil
	}
	return []godo.Domain{{Name: "bar.com"}, {Name: "bar.de"}}, nil, nil
}

func (m *mockDigitalOceanClient) Create(context.Context, *godo.DomainCreateRequest) (*godo.Domain, *godo.Response, error) {
	return &godo.Domain{Name: "example.com"}, nil, nil
}

func (m *mockDigitalOceanClient) CreateRecord(context.Context, string, *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	return &godo.DomainRecord{ID: 1, Name: "new", Type: "CNAME"}, nil, nil
}

func (m *mockDigitalOceanClient) Delete(context.Context, string) (*godo.Response, error) {
	return nil, fmt.Errorf("failed to delete domain")
}

func (m *mockDigitalOceanClient) DeleteRecord(ctx context.Context, domain string, id int) (*godo.Response, error) {
	return nil, fmt.Errorf("failed to delete record")
}

func (m *mockDigitalOceanClient) EditRecord(ctx context.Context, domain string, id int, editRequest *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	return &godo.DomainRecord{ID: 1}, nil, nil
}

func (m *mockDigitalOceanClient) Get(ctx context.Context, name string) (*godo.Domain, *godo.Response, error) {
	return &godo.Domain{Name: "example.com"}, nil, nil
}

func (m *mockDigitalOceanClient) Record(ctx context.Context, domain string, id int) (*godo.DomainRecord, *godo.Response, error) {
	return &godo.DomainRecord{ID: 1}, nil, nil
}

func (m *mockDigitalOceanClient) Records(ctx context.Context, domain string, opt *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	m.mu.Lock()
	m.recordsCalls++
	calls := m.recordsCalls
	m.mu.Unlock()
	if calls > fakeMaxCalls {
		return nil, nil, fmt.Errorf("more than %d Records calls", fakeMaxCalls)
	}
	switch domain {
	case "foo.com":
		if opt == nil || opt.Page == 0 {
			return []godo.DomainRecord{
				{ID: 1, Name: "foo.ext-dns-test", Type: "CNAME"},
				{ID: 2, Name: "bar.ext-dns-test", Type: "CNAME"},
				{ID: 3, Name: "@", Type: endpoint.RecordTypeCNAME},
				{ID: 4, Name: "@", Type: endpoint.RecordTypeMX, Priority: 10, Data: "mx1.foo.com."},
				{ID: 5, Name: "@", Type: endpoint.RecordTypeMX, Priority: 10, Data: "mx2.foo.com."},
				{ID: 6, Name: "@", Type: endpoint.RecordTypeTXT, Data: "SOME-TXT-TEXT"},
			}, &godo.Response{
				Links: &godo.Links{
					Pages: &godo.Pages{
						Next: "http://example.com/v2/domains/?page=2",
						Last: "1234",
					},
				},
			}, nil
		}
		return []godo.DomainRecord{{ID: 3, Name: "baz.ext-dns-test", Type: "A"}}, nil, nil
	case "example.com":
		if opt == nil || opt.Page == 0 {
			return []godo.DomainRecord{{ID: 1, Name: "new", Type: "CNAME"}}, &godo.Response{
				Links: &godo.Links{
					Pages: &godo.Pages{
						Next: "http://example.com/v2/domains/?page=2",
						Last: "1234",
					},
				},
			}, nil
		}
		return nil, nil, nil
	default:
		return nil, nil, nil
	}
}

type mockDigitalOceanRecordsFail struct{}

func (m *mockDigitalOceanRecordsFail) RecordsByName(context.Context, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanRecordsFail) RecordsByTypeAndName(context.Context, string, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanRecordsFail) RecordsByType(context.Context, string, string, *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return nil, nil, nil
}

func (m *mockDigitalOceanRecordsFail) List(context.Context, *godo.ListOptions) ([]godo.Domain, *godo.Response, error) {
	return []godo.Domain{{Name: "foo.com"}, {Name: "bar.com"}}, nil, nil
}

func (m *mockDigitalOceanRecordsFail) Create(context.Context, *godo.DomainCreateRequest) (*godo.Domain, *godo.Response, error) {
	return &godo.Domain{Name: "example.com"}, nil, nil
}

func (m *mockDigitalOceanRecordsFail) CreateRecord(context.Context, string, *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	return &godo.DomainRecord{ID: 1}, nil, nil
}

func (m *mockDigitalOceanRecordsFail) Delete(context.Context, string) (*godo.Response, error) {
	return nil, fmt.Errorf("failed to delete record")
}

func (m *mockDigitalOceanRecordsFail) DeleteRecord(ctx context.Context, domain string, id int) (*godo.Response, error) {
	return nil, fmt.Errorf("failed to delete record")
}

func (m *mockDigitalOceanRecordsFail) EditRecord(ctx context.Context, domain string, id int, editRequest *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	return &godo.DomainRecord{ID: 1}, nil, nil
}

func (m *mockDigitalOceanRecordsFail) Get(ctx context.Context, name string) (*godo.Domain, *godo.Response, error) {
	return &godo.Domain{Name: "example.com"}, nil, nil
}

func (m *mockDigitalOceanRecordsFail) Record(ctx context.Context, domain string, id int) (*godo.DomainRecord, *godo.Response, error) {
	return nil, nil, fmt.Errorf("Failed to get records")
}

func (m *mockDigitalOceanRecordsFail) Records(ctx context.Context, domain string, opt *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	return []godo.DomainRecord{}, nil, fmt.Errorf("Failed to get records")
}

func isEmpty(xs any) bool {
	if xs != nil {
		objValue := reflect.ValueOf(xs)
		return objValue.Len() == 0
	}
	return true
}

func elementsMatch(t *testing.T, listA, listB any, msgAndArgs ...any) bool {
	switch {
	case listA == nil && listB == nil:
		return true
	case listA == nil:
		return isEmpty(listB)
	case listB == nil:
		return isEmpty(listA)
	}

	aKind := reflect.TypeOf(listA).Kind()
	bKind := reflect.TypeOf(listB).Kind()

	if aKind != reflect.Array && aKind != reflect.Slice {
		return assert.Fail(t, fmt.Sprintf("%q has an unsupported type %s", listA, aKind), msgAndArgs...)
	}

	if bKind != reflect.Array && bKind != reflect.Slice {
		return assert.Fail(t, fmt.Sprintf("%q has an unsupported type %s", listB, bKind), msgAndArgs...)
	}

	aValue := reflect.ValueOf(listA)
	bValue := reflect.ValueOf(listB)

	aLen := aValue.Len()
	bLen := bValue.Len()

	if aLen != bLen {
		return assert.Fail(t, fmt.Sprintf("lengths don't match: %d != %d", aLen, bLen), msgAndArgs...)
	}

	visited := make([]bool, bLen)
	for i := range aLen {
		element := aValue.Index(i).Interface()
		found := false
		for j := range bLen {
			if visited[j] {
				continue
			}
			if cmp.Equal(bValue.Index(j).Interface(), element) {
				visited[j] = true
				found = true
				break
			}
		}
		if !found {
			return assert.Fail(t, fmt.Sprintf("element %s appears more times in %s than in %s", element, aValue, bValue), msgAndArgs...)
		}
	}

	return true
}

func TestDigitalOceanZones(t *testing.T) {
	provider := &Provider{
		client:       &mockDigitalOceanClient{},
		domainFilter: endpoint.NewDomainFilter([]string{"com"}),
	}

	zones, err := provider.zones(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	validateDigitalOceanZones(t, zones, []godo.Domain{
		{Name: "foo.com"}, {Name: "example.com"}, {Name: "bar.com"},
	})
}

func TestDigitalOceanMakeDomainEditRequest(t *testing.T) {
	// Ensure that records at the root of the zone get `@` as the name.
	r1 := makeDomainEditRequest("example.com", "example.com", endpoint.RecordTypeA,
		"1.2.3.4", defaultTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type: endpoint.RecordTypeA,
		Name: "@",
		Data: "1.2.3.4",
		TTL:  defaultTTL,
	}, r1)

	// Ensure the CNAME records have a `.` appended.
	r2 := makeDomainEditRequest("example.com", "foo.example.com", endpoint.RecordTypeCNAME,
		"bar.example.com", defaultTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type: endpoint.RecordTypeCNAME,
		Name: "foo",
		Data: "bar.example.com.",
		TTL:  defaultTTL,
	}, r2)

	// Ensure that CNAME records do not have an extra `.` appended if they already have a `.`
	r3 := makeDomainEditRequest("example.com", "foo.example.com", endpoint.RecordTypeCNAME,
		"bar.example.com.", defaultTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type: endpoint.RecordTypeCNAME,
		Name: "foo",
		Data: "bar.example.com.",
		TTL:  defaultTTL,
	}, r3)

	// Ensure that custom TTLs can be set
	customTTL := 600
	r4 := makeDomainEditRequest("example.com", "foo.example.com", endpoint.RecordTypeCNAME,
		"bar.example.com.", customTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type: endpoint.RecordTypeCNAME,
		Name: "foo",
		Data: "bar.example.com.",
		TTL:  customTTL,
	}, r4)

	// Ensure that MX records have `.` appended.
	r5 := makeDomainEditRequest("example.com", "foo.example.com", endpoint.RecordTypeMX,
		"10 mx.example.com", defaultTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type:     endpoint.RecordTypeMX,
		Name:     "foo",
		Data:     "mx.example.com.",
		Priority: 10,
		TTL:      defaultTTL,
	}, r5)

	// Ensure that MX records do not have an extra `.` appended if they already have a `.`
	r6 := makeDomainEditRequest("example.com", "foo.example.com", endpoint.RecordTypeMX,
		"10 mx.example.com.", defaultTTL)
	assert.Equal(t, &godo.DomainRecordEditRequest{
		Type:     endpoint.RecordTypeMX,
		Name:     "foo",
		Data:     "mx.example.com.",
		Priority: 10,
		TTL:      defaultTTL,
	}, r6)
}

func TestDigitalOceanApplyChanges(t *testing.T) {
	changes := &plan.Changes{}
	provider := &Provider{
		client: &mockDigitalOceanClient{},
	}
	changes.Create = []*endpoint.Endpoint{
		{DNSName: "new.ext-dns-test.bar.com", Targets: endpoint.Targets{"target"}},
		{DNSName: "new.ext-dns-test-with-ttl.bar.com", Targets: endpoint.Targets{"target"}, RecordTTL: 100},
		{DNSName: "new.ext-dns-test.unexpected.com", Targets: endpoint.Targets{"target"}},
		{DNSName: "bar.com", Targets: endpoint.Targets{"target"}},
	}
	changes.Delete = []*endpoint.Endpoint{{DNSName: "foobar.ext-dns-test.bar.com", Targets: endpoint.Targets{"target"}}}
	changes.UpdateOld = []*endpoint.Endpoint{{DNSName: "foobar.ext-dns-test.bar.de", Targets: endpoint.Targets{"target-old"}}}
	changes.UpdateNew = []*endpoint.Endpoint{{DNSName: "foobar.ext-dns-test.foo.com", Targets: endpoint.Targets{"target-new"}, RecordType: "CNAME", RecordTTL: 100}}
	err := provider.ApplyChanges(context.Background(), changes)
	if err != nil {
		t.Errorf("should not fail, %s", err)
	}
}

func TestDigitalOceanProcessCreateActions(t *testing.T) {
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": nil,
	}

	createsByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("foo.example.com", endpoint.RecordTypeA, "1.2.3.4"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeCNAME, "foo.example.com"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeMX, "10 mx.example.com"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeTXT, "SOME-TXT-TEXT"),
		},
	}

	var chg changes
	err := processCreateActions(recordsByDomain, createsByDomain, &chg)
	require.NoError(t, err)

	assert.Len(t, chg.Creates, 4)
	assert.Empty(t, chg.Updates)
	assert.Empty(t, chg.Deletes)

	expectedCreates := []*changeCreate{
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "1.2.3.4",
				TTL:  defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "@",
				Type: endpoint.RecordTypeCNAME,
				Data: "foo.example.com.",
				TTL:  defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name:     "@",
				Type:     endpoint.RecordTypeMX,
				Priority: 10,
				Data:     "mx.example.com.",
				TTL:      defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "@",
				Type: endpoint.RecordTypeTXT,
				Data: "SOME-TXT-TEXT",
				TTL:  defaultTTL,
			},
		},
	}

	if !elementsMatch(t, expectedCreates, chg.Creates) {
		assert.Failf(t, "diff: %s", cmp.Diff(expectedCreates, chg.Creates))
	}
}

func TestDigitalOceanProcessUpdateActions(t *testing.T) {
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": {
			{
				ID:   1,
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "1.2.3.4",
				TTL:  defaultTTL,
			},
			{
				ID:   2,
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "5.6.7.8",
				TTL:  defaultTTL,
			},
			{
				ID:   3,
				Name: "@",
				Type: endpoint.RecordTypeCNAME,
				Data: "foo.example.com.",
				TTL:  defaultTTL,
			},
			{
				ID:       4,
				Name:     "@",
				Type:     endpoint.RecordTypeMX,
				Data:     "mx1.example.com.",
				Priority: 10,
				TTL:      defaultTTL,
			},
			{
				ID:       5,
				Name:     "@",
				Type:     endpoint.RecordTypeMX,
				Data:     "mx2.example.com.",
				Priority: 10,
				TTL:      defaultTTL,
			},
			{
				ID:   6,
				Name: "@",
				Type: endpoint.RecordTypeTXT,
				Data: "SOME_TXTX_TEXT",
				TTL:  defaultTTL,
			},
		},
	}

	updatesByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("foo.example.com", endpoint.RecordTypeA, "10.11.12.13"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeCNAME, "bar.example.com"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeMX, "10 mx3.example.com"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeTXT, "ANOTHER-TXT"),
		},
	}

	var chg changes
	err := processUpdateActions(recordsByDomain, updatesByDomain, &chg)
	require.NoError(t, err)

	assert.Len(t, chg.Creates, 4)
	assert.Empty(t, chg.Updates)
	assert.Len(t, chg.Deletes, 6)

	expectedCreates := []*changeCreate{
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "10.11.12.13",
				TTL:  defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "@",
				Type: endpoint.RecordTypeCNAME,
				Data: "bar.example.com.",
				TTL:  defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name:     "@",
				Type:     endpoint.RecordTypeMX,
				Data:     "mx3.example.com.",
				Priority: 10,
				TTL:      defaultTTL,
			},
		},
		{
			Domain: "example.com",
			Options: &godo.DomainRecordEditRequest{
				Name: "@",
				Type: endpoint.RecordTypeTXT,
				Data: "ANOTHER-TXT",
				TTL:  defaultTTL,
			},
		},
	}

	if !elementsMatch(t, expectedCreates, chg.Creates) {
		assert.Failf(t, "diff: %s", cmp.Diff(expectedCreates, chg.Creates))
	}

	expectedDeletes := []*changeDelete{
		{Domain: "example.com", RecordID: 1},
		{Domain: "example.com", RecordID: 2},
		{Domain: "example.com", RecordID: 3},
		{Domain: "example.com", RecordID: 4},
		{Domain: "example.com", RecordID: 5},
		{Domain: "example.com", RecordID: 6},
	}

	if !elementsMatch(t, expectedDeletes, chg.Deletes) {
		assert.Failf(t, "diff: %s", cmp.Diff(expectedDeletes, chg.Deletes))
	}
}

func TestDigitalOceanProcessDeleteActions(t *testing.T) {
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": {
			{
				ID:   1,
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "1.2.3.4",
				TTL:  defaultTTL,
			},
			// This record will not be deleted because it represents a target not specified to be deleted.
			{
				ID:   2,
				Name: "foo",
				Type: endpoint.RecordTypeA,
				Data: "5.6.7.8",
				TTL:  defaultTTL,
			},
			{
				ID:   3,
				Name: "@",
				Type: endpoint.RecordTypeCNAME,
				Data: "foo.example.com.",
				TTL:  defaultTTL,
			},
		},
	}

	deletesByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("foo.example.com", endpoint.RecordTypeA, "1.2.3.4"),
			endpoint.NewEndpoint("example.com", endpoint.RecordTypeCNAME, "foo.example.com"),
		},
	}

	var chg changes
	err := processDeleteActions(recordsByDomain, deletesByDomain, &chg)
	require.NoError(t, err)

	assert.Empty(t, chg.Creates)
	assert.Empty(t, chg.Updates)
	assert.Len(t, chg.Deletes, 2)

	expectedDeletes := []*changeDelete{
		{Domain: "example.com", RecordID: 1},
		{Domain: "example.com", RecordID: 3},
	}

	if !elementsMatch(t, expectedDeletes, chg.Deletes) {
		assert.Failf(t, "diff: %s", cmp.Diff(expectedDeletes, chg.Deletes))
	}
}

func TestDigitalOceanProcessDeleteActionsMX(t *testing.T) {
	// DO API stores MX records with Priority and Data (host) as separate fields.
	// Endpoint targets use "priority host" format (e.g. "10 mxa.eu.mailgun.org").
	// The delete logic must parse the priority from the target before comparing with record.Data.
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": {
			{
				ID:       10,
				Name:     "mail",
				Type:     endpoint.RecordTypeMX,
				Data:     "mxa.eu.mailgun.org.",
				Priority: 10,
				TTL:      defaultTTL,
			},
			{
				ID:       11,
				Name:     "mail",
				Type:     endpoint.RecordTypeMX,
				Data:     "mxb.eu.mailgun.org.",
				Priority: 10,
				TTL:      defaultTTL,
			},
		},
	}

	deletesByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("mail.example.com", endpoint.RecordTypeMX, "10 mxa.eu.mailgun.org", "10 mxb.eu.mailgun.org"),
		},
	}

	var chg changes
	err := processDeleteActions(recordsByDomain, deletesByDomain, &chg)
	require.NoError(t, err)

	assert.Empty(t, chg.Creates)
	assert.Empty(t, chg.Updates)
	assert.Len(t, chg.Deletes, 2, "Both MX records should be deleted")

	expectedDeletes := []*changeDelete{
		{Domain: "example.com", RecordID: 10},
		{Domain: "example.com", RecordID: 11},
	}

	if !elementsMatch(t, expectedDeletes, chg.Deletes) {
		assert.Failf(t, "diff: %s", cmp.Diff(expectedDeletes, chg.Deletes))
	}
}

func TestDigitalOceanGetMatchingDomainRecords(t *testing.T) {
	records := []godo.DomainRecord{
		{
			ID:   1,
			Name: "foo",
			Type: endpoint.RecordTypeCNAME,
			Data: "baz.org.",
		},
		{
			ID:   2,
			Name: "baz",
			Type: endpoint.RecordTypeA,
			Data: "1.2.3.4",
		},
		{
			ID:   3,
			Name: "baz",
			Type: endpoint.RecordTypeA,
			Data: "5.6.7.8",
		},
		{
			ID:   4,
			Name: "@",
			Type: endpoint.RecordTypeA,
			Data: "9.10.11.12",
		},
		{
			ID:       5,
			Name:     "@",
			Type:     endpoint.RecordTypeMX,
			Priority: 10,
			Data:     "mx1.foo.com.",
		},
		{
			ID:       6,
			Name:     "@",
			Type:     endpoint.RecordTypeMX,
			Priority: 10,
			Data:     "mx2.foo.com.",
		},
		{
			ID:   7,
			Name: "@",
			Type: endpoint.RecordTypeTXT,
			Data: "MYTXT",
		},
	}

	ep1 := endpoint.NewEndpoint("foo.com", endpoint.RecordTypeCNAME)
	assert.Len(t, getMatchingDomainRecords(records, "com", ep1), 1)

	ep2 := endpoint.NewEndpoint("foo.com", endpoint.RecordTypeA)
	assert.Empty(t, getMatchingDomainRecords(records, "com", ep2))

	ep3 := endpoint.NewEndpoint("baz.org", endpoint.RecordTypeA)
	r := getMatchingDomainRecords(records, "org", ep3)
	assert.Len(t, r, 2)
	assert.ElementsMatch(t, r, []godo.DomainRecord{
		{
			ID:   2,
			Name: "baz",
			Type: endpoint.RecordTypeA,
			Data: "1.2.3.4",
		},
		{
			ID:   3,
			Name: "baz",
			Type: endpoint.RecordTypeA,
			Data: "5.6.7.8",
		},
	})

	ep4 := endpoint.NewEndpoint("example.com", endpoint.RecordTypeA)
	r2 := getMatchingDomainRecords(records, "example.com", ep4)
	assert.Len(t, r2, 1)
	assert.Equal(t, "9.10.11.12", r2[0].Data)

	ep5 := endpoint.NewEndpoint("example.com", endpoint.RecordTypeMX)
	r3 := getMatchingDomainRecords(records, "example.com", ep5)
	assert.Len(t, r3, 2)
	assert.Equal(t, "mx1.foo.com.", r3[0].Data)
	assert.Equal(t, "mx2.foo.com.", r3[1].Data)

	ep6 := endpoint.NewEndpoint("example.com", endpoint.RecordTypeTXT)
	r4 := getMatchingDomainRecords(records, "example.com", ep6)
	assert.Len(t, r4, 1)
	assert.Equal(t, "MYTXT", r4[0].Data)
}

func validateDigitalOceanZones(t *testing.T, zones []godo.Domain, expected []godo.Domain) {
	require.Len(t, zones, len(expected))

	for i, zone := range zones {
		assert.Equal(t, expected[i].Name, zone.Name)
	}
}

func TestDigitalOceanRecord(t *testing.T) {
	provider := &Provider{
		client: &mockDigitalOceanClient{},
	}

	records, err := provider.fetchRecords(context.Background(), "example.com", 1)
	if err != nil {
		t.Fatal(err)
	}
	expected := []godo.DomainRecord{{ID: 1, Name: "new", Type: "CNAME"}}
	require.Len(t, records, len(expected))
	for i, record := range records {
		assert.Equal(t, expected[i].Name, record.Name)
	}
}

func TestDigitalOceanAllRecords(t *testing.T) {
	provider := &Provider{
		client: &mockDigitalOceanClient{},
	}
	ctx := context.Background()

	records, err := provider.Records(ctx)
	if err != nil {
		t.Errorf("should not fail, %s", err)
	}
	require.Len(t, records, 7)

	provider.client = &mockDigitalOceanRecordsFail{}
	_, err = provider.Records(ctx)
	if err == nil {
		t.Errorf("expected to fail, %s", err)
	}
}

func TestDigitalOceanMergeRecordsByNameType(t *testing.T) {
	xs := []*endpoint.Endpoint{
		endpoint.NewEndpoint("foo.example.com", "A", "1.2.3.4"),
		endpoint.NewEndpoint("bar.example.com", "A", "1.2.3.4"),
		endpoint.NewEndpoint("foo.example.com", "A", "5.6.7.8"),
		endpoint.NewEndpoint("foo.example.com", "CNAME", "somewhere.out.there.com"),
		endpoint.NewEndpoint("bar.example.com", "MX", "10 bar.mx1.com"),
		endpoint.NewEndpoint("bar.example.com", "MX", "10 bar.mx2.com"),
		endpoint.NewEndpoint("foo.example.com", "TXT", "txtone"),
		endpoint.NewEndpoint("foo.example.com", "TXT", "txttwo"),
	}

	merged := mergeEndpointsByNameType(xs)

	assert.Len(t, merged, 5)
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].DNSName != merged[j].DNSName {
			return merged[i].DNSName < merged[j].DNSName
		}
		return merged[i].RecordType < merged[j].RecordType
	})
	assert.Equal(t, "bar.example.com", merged[0].DNSName)
	assert.Equal(t, "A", merged[0].RecordType)
	assert.Len(t, merged[0].Targets, 1)
	assert.Equal(t, "1.2.3.4", merged[0].Targets[0])
	assert.Equal(t, "MX", merged[1].RecordType)
	assert.Len(t, merged[1].Targets, 2)
	assert.ElementsMatch(t, []string{"10 bar.mx1.com", "10 bar.mx2.com"}, merged[1].Targets)

	assert.Equal(t, "foo.example.com", merged[2].DNSName)
	assert.Equal(t, "A", merged[2].RecordType)
	assert.Len(t, merged[2].Targets, 2)
	assert.ElementsMatch(t, []string{"1.2.3.4", "5.6.7.8"}, merged[2].Targets)

	assert.Equal(t, "foo.example.com", merged[3].DNSName)
	assert.Equal(t, "CNAME", merged[3].RecordType)
	assert.Len(t, merged[3].Targets, 1)
	assert.Equal(t, "somewhere.out.there.com", merged[3].Targets[0])

	assert.Equal(t, "foo.example.com", merged[4].DNSName)
	assert.Equal(t, "TXT", merged[4].RecordType)
	assert.Len(t, merged[4].Targets, 2)
	assert.ElementsMatch(t, []string{"txtone", "txttwo"}, merged[4].Targets)
}

// Test for trailing dot normalization fix
func TestDigitalOceanTrailingDotNormalization(t *testing.T) {
	// This test verifies that CNAME records with trailing dots in DO API
	// are correctly matched with endpoints without trailing dots
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": {
			{
				ID:   1,
				Name: "www",
				Type: endpoint.RecordTypeCNAME,
				Data: "target.example.com.", // DO API returns with trailing dot
				TTL:  defaultTTL,
			},
		},
	}

	// Update with endpoint that doesn't have trailing dot
	updatesByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeCNAME, "target.example.com"), // No trailing dot
		},
	}

	var chg changes
	err := processUpdateActions(recordsByDomain, updatesByDomain, &chg)
	require.NoError(t, err)

	// Should update existing record, not create + delete
	assert.Len(t, chg.Updates, 1)
	assert.Empty(t, chg.Creates)
	assert.Empty(t, chg.Deletes)
}

// Test for trailing dot normalization in delete actions
func TestDigitalOceanTrailingDotNormalizationDelete(t *testing.T) {
	recordsByDomain := map[string][]godo.DomainRecord{
		"example.com": {
			{
				ID:   1,
				Name: "www",
				Type: endpoint.RecordTypeCNAME,
				Data: "target.example.com.", // DO API returns with trailing dot
				TTL:  defaultTTL,
			},
		},
	}

	// Delete with endpoint that doesn't have trailing dot
	deletesByDomain := map[string][]*endpoint.Endpoint{
		"example.com": {
			endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeCNAME, "target.example.com"), // No trailing dot
		},
	}

	var chg changes
	err := processDeleteActions(recordsByDomain, deletesByDomain, &chg)
	require.NoError(t, err)

	// Should delete the record
	assert.Len(t, chg.Deletes, 1)
	assert.Equal(t, 1, chg.Deletes[0].RecordID)
}

const fakeMaxCalls = 100

type createdRecord struct {
	Domain  string
	Request godo.DomainRecordEditRequest
}

type editedRecord struct {
	Domain  string
	ID      int
	Request godo.DomainRecordEditRequest
}

type deletedRecord struct {
	Domain string
	ID     int
}

type fakeDomains struct {
	godo.DomainsService

	zones          []godo.Domain
	records        map[string][]godo.DomainRecord
	lastLink       string
	nilResponse    bool
	noLinks        bool
	recordsErrPage int
	listErr        error
	createErr      error
	editErr        error
	deleteErr      error
	gate           chan struct{}
	blockFromPage  int

	mu      sync.Mutex
	calls   int
	blocked map[string]int
	created []createdRecord
	edited  []editedRecord
	deleted []deletedRecord
}

func (f *fakeDomains) countCall() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls > fakeMaxCalls {
		return fmt.Errorf("more than %d API calls", fakeMaxCalls)
	}
	return nil
}

func (f *fakeDomains) blockedSnapshot() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	snapshot := map[string]int{}
	for domain, n := range f.blocked {
		snapshot[domain] = n
	}
	return snapshot
}

func fakePage[T any](items []T, opt *godo.ListOptions, baseURL string) ([]T, *godo.Response, error) {
	perPage, page := 0, 0
	if opt != nil {
		perPage, page = opt.PerPage, opt.Page
	}
	if perPage <= 0 {
		perPage = max(len(items), 1)
	}
	page = max(page, 1)
	total := max((len(items)+perPage-1)/perPage, 1)
	if page > total {
		return nil, nil, fmt.Errorf("page %d is out of range 1..%d", page, total)
	}
	start := (page - 1) * perPage
	end := min(start+perPage, len(items))
	resp := &godo.Response{Links: &godo.Links{}}
	if total > 1 {
		pageURL := func(n int) string { return fmt.Sprintf("%s?page=%d", baseURL, n) }
		pages := &godo.Pages{First: pageURL(1)}
		if page > 1 {
			pages.Prev = pageURL(page - 1)
		}
		if page < total {
			pages.Next = pageURL(page + 1)
			pages.Last = pageURL(total)
		}
		resp.Links.Pages = pages
	}
	return items[start:end], resp, nil
}

func (f *fakeDomains) List(_ context.Context, opt *godo.ListOptions) ([]godo.Domain, *godo.Response, error) {
	if err := f.countCall(); err != nil {
		return nil, nil, err
	}
	if f.listErr != nil {
		return nil, nil, f.listErr
	}
	return fakePage(f.zones, opt, "https://api.digitalocean.com/v2/domains")
}

func (f *fakeDomains) Records(ctx context.Context, domain string, opt *godo.ListOptions) ([]godo.DomainRecord, *godo.Response, error) {
	if err := f.countCall(); err != nil {
		return nil, nil, err
	}
	page := 1
	if opt != nil {
		page = max(opt.Page, 1)
	}
	if f.gate != nil && page >= f.blockFromPage {
		f.mu.Lock()
		if f.blocked == nil {
			f.blocked = map[string]int{}
		}
		f.blocked[domain]++
		f.mu.Unlock()
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	if f.recordsErrPage == page {
		return nil, nil, fmt.Errorf("records page %d of %s failed", page, domain)
	}
	if f.nilResponse {
		return f.records[domain], nil, nil
	}
	if f.noLinks {
		return f.records[domain], &godo.Response{}, nil
	}
	records, resp, err := fakePage(f.records[domain], opt, "https://api.digitalocean.com/v2/domains/"+domain+"/records")
	if err != nil {
		return nil, nil, err
	}
	if f.lastLink != "" && resp.Links.Pages != nil && resp.Links.Pages.Last != "" {
		resp.Links.Pages.Last = f.lastLink
	}
	return records, resp, nil
}

func (f *fakeDomains) CreateRecord(_ context.Context, domain string, req *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, createdRecord{Domain: domain, Request: *req})
	if f.createErr != nil {
		return nil, nil, f.createErr
	}
	return &godo.DomainRecord{ID: 1000 + len(f.created)}, nil, nil
}

func (f *fakeDomains) EditRecord(_ context.Context, domain string, id int, req *godo.DomainRecordEditRequest) (*godo.DomainRecord, *godo.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edited = append(f.edited, editedRecord{Domain: domain, ID: id, Request: *req})
	if f.editErr != nil {
		return nil, nil, f.editErr
	}
	return &godo.DomainRecord{ID: id}, nil, nil
}

func (f *fakeDomains) DeleteRecord(_ context.Context, domain string, id int) (*godo.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, deletedRecord{Domain: domain, ID: id})
	return nil, f.deleteErr
}

func newFakeProvider(fake *fakeDomains, pageSize, workers int) *Provider {
	return &Provider{
		client:       fake,
		domainFilter: endpoint.NewDomainFilter([]string{}),
		apiPageSize:  pageSize,
		workers:      workers,
	}
}

func numberedRecords(n int) []godo.DomainRecord {
	records := make([]godo.DomainRecord, 0, n)
	for i := 1; i <= n; i++ {
		records = append(records, godo.DomainRecord{
			ID:   i,
			Name: fmt.Sprintf("h%d", i),
			Type: endpoint.RecordTypeA,
			Data: fmt.Sprintf("10.0.0.%d", i),
			TTL:  300,
		})
	}
	return records
}

func numberedEndpoints(zone string, n int) map[string][]string {
	want := map[string][]string{}
	for i := 1; i <= n; i++ {
		want[fmt.Sprintf("h%d.%s A 300", i, zone)] = []string{fmt.Sprintf("10.0.0.%d", i)}
	}
	return want
}

func endpointSummary(eps []*endpoint.Endpoint) map[string][]string {
	summary := map[string][]string{}
	for _, ep := range eps {
		targets := append([]string(nil), ep.Targets...)
		sort.Strings(targets)
		summary[fmt.Sprintf("%s %s %d", ep.DNSName, ep.RecordType, ep.RecordTTL)] = targets
	}
	return summary
}

func captureLogs(t *testing.T) *logtest.Hook {
	t.Helper()
	logger := log.StandardLogger()
	previous := logger.ReplaceHooks(make(log.LevelHooks))
	hook := logtest.NewLocal(logger)
	t.Cleanup(func() { logger.ReplaceHooks(previous) })
	return hook
}

func logEntries(hook *logtest.Hook, message string) []log.Entry {
	var entries []log.Entry
	for _, entry := range hook.AllEntries() {
		if entry.Message == message {
			entries = append(entries, *entry)
		}
	}
	return entries
}

func TestNewProviderReturnsProviderWithConfiguredDomainFilter(t *testing.T) {
	cfg := DefaultConfig()
	cfg.APIToken = "test-token"
	cfg.DomainFilter = []string{"example.com"}

	p, err := NewProvider(cfg)
	require.NoError(t, err)
	require.NotNil(t, p)

	assert.True(t, p.GetDomainFilter().Match("www.example.com"))
	assert.False(t, p.GetDomainFilter().Match("www.example.org"))
}

func TestProviderRecordsConvertsDomainRecordsToEndpoints(t *testing.T) {
	fake := &fakeDomains{
		zones: []godo.Domain{{Name: "example.com"}},
		records: map[string][]godo.DomainRecord{
			"example.com": {
				{ID: 1, Name: "@", Type: endpoint.RecordTypeA, Data: "10.0.0.1", TTL: 300},
				{ID: 2, Name: "*", Type: endpoint.RecordTypeA, Data: "9.9.9.9", TTL: 300},
				{ID: 3, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300},
				{ID: 4, Name: "www", Type: endpoint.RecordTypeA, Data: "5.6.7.8", TTL: 300},
				{ID: 5, Name: "blog", Type: endpoint.RecordTypeCNAME, Data: "www.example.com.", TTL: 300},
				{ID: 6, Name: "@", Type: endpoint.RecordTypeTXT, Data: "hello world", TTL: 600},
				{ID: 7, Name: "@", Type: endpoint.RecordTypeMX, Data: "mx1.example.com.", Priority: 10, TTL: 300},
				{ID: 8, Name: "@", Type: "CAA", Data: "0 issue \"letsencrypt.org\"", TTL: 300},
			},
		},
	}

	eps, err := newFakeProvider(fake, 50, 1).Records(context.Background())
	require.NoError(t, err)

	assert.Equal(t, map[string][]string{
		"example.com A 300":          {"10.0.0.1"},
		"*.example.com A 300":        {"9.9.9.9"},
		"www.example.com A 300":      {"1.2.3.4", "5.6.7.8"},
		"blog.example.com CNAME 300": {"www.example.com"},
		"example.com TXT 600":        {"hello world"},
		"example.com MX 300":         {"10 mx1.example.com"},
	}, endpointSummary(eps))
}

func TestProviderRecordsFollowsZonePages(t *testing.T) {
	fake := &fakeDomains{
		zones: []godo.Domain{{Name: "a.com"}, {Name: "b.com"}, {Name: "c.com"}},
		records: map[string][]godo.DomainRecord{
			"a.com": numberedRecords(1),
			"b.com": numberedRecords(1),
			"c.com": numberedRecords(1),
		},
	}

	eps, err := newFakeProvider(fake, 1, 1).Records(context.Background())
	require.NoError(t, err)

	assert.Equal(t, map[string][]string{
		"h1.a.com A 300": {"10.0.0.1"},
		"h1.b.com A 300": {"10.0.0.1"},
		"h1.c.com A 300": {"10.0.0.1"},
	}, endpointSummary(eps))
}

func TestProviderRecordsFollowsRecordPagesWithOneWorker(t *testing.T) {
	fake := &fakeDomains{
		zones:   []godo.Domain{{Name: "example.com"}},
		records: map[string][]godo.DomainRecord{"example.com": numberedRecords(3)},
	}

	eps, err := newFakeProvider(fake, 1, 1).Records(context.Background())
	require.NoError(t, err)

	assert.Equal(t, numberedEndpoints("example.com", 3), endpointSummary(eps))
}

func runRecordsBlocked(t *testing.T, fake *fakeDomains, p *Provider) (map[string]int, []*endpoint.Endpoint, error) {
	t.Helper()
	fake.gate = make(chan struct{})
	var (
		eps []*endpoint.Endpoint
		err error
	)
	done := make(chan struct{})
	go func() {
		eps, err = p.Records(context.Background())
		close(done)
	}()
	synctest.Wait()
	blocked := fake.blockedSnapshot()
	close(fake.gate)
	<-done
	return blocked, eps, err
}

func TestProviderRecordsFetchesPagesOfOneZoneInParallel(t *testing.T) {
	for _, pages := range []int{4, 9, 10} {
		t.Run(fmt.Sprintf("%d pages", pages), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := &fakeDomains{
					zones:         []godo.Domain{{Name: "example.com"}},
					records:       map[string][]godo.DomainRecord{"example.com": numberedRecords(pages)},
					blockFromPage: 2,
				}

				blocked, eps, err := runRecordsBlocked(t, fake, newFakeProvider(fake, 1, 3))
				require.NoError(t, err)

				assert.Equal(t, map[string]int{"example.com": 3}, blocked)
				assert.Equal(t, numberedEndpoints("example.com", pages), endpointSummary(eps))
			})
		})
	}
}

func TestProviderRecordsSplitsWorkersBetweenZones(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeDomains{
			zones: []godo.Domain{{Name: "a.com"}, {Name: "b.com"}},
			records: map[string][]godo.DomainRecord{
				"a.com": numberedRecords(5),
				"b.com": numberedRecords(5),
			},
			blockFromPage: 2,
		}

		blocked, eps, err := runRecordsBlocked(t, fake, newFakeProvider(fake, 1, 4))
		require.NoError(t, err)

		assert.Equal(t, map[string]int{"a.com": 2, "b.com": 2}, blocked)
		want := numberedEndpoints("a.com", 5)
		for key, targets := range numberedEndpoints("b.com", 5) {
			want[key] = targets
		}
		assert.Equal(t, want, endpointSummary(eps))
	})
}

func TestProviderRecordsFetchesNoMoreZonesAtOnceThanWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeDomains{
			zones: []godo.Domain{{Name: "a.com"}, {Name: "b.com"}, {Name: "c.com"}},
			records: map[string][]godo.DomainRecord{
				"a.com": numberedRecords(1),
				"b.com": numberedRecords(1),
				"c.com": numberedRecords(1),
			},
			blockFromPage: 1,
		}

		blocked, eps, err := runRecordsBlocked(t, fake, newFakeProvider(fake, 50, 2))
		require.NoError(t, err)

		total := 0
		for _, n := range blocked {
			total += n
		}
		assert.Equal(t, 2, total)
		assert.Len(t, eps, 3)
	})
}

func TestProviderRecordsWithZeroWorkersStillFetchesRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeDomains{
			zones: []godo.Domain{{Name: "a.com"}, {Name: "b.com"}},
			records: map[string][]godo.DomainRecord{
				"a.com": numberedRecords(2),
				"b.com": numberedRecords(1),
			},
		}

		eps, err := newFakeProvider(fake, 1, 0).Records(context.Background())
		require.NoError(t, err)

		assert.Len(t, eps, 3)
	})
}

func TestProviderRecordsFallsBackToSequentialFetchWhenLastLinkHasNoPage(t *testing.T) {
	fake := &fakeDomains{
		zones:    []godo.Domain{{Name: "example.com"}},
		records:  map[string][]godo.DomainRecord{"example.com": numberedRecords(3)},
		lastLink: "1234567",
	}

	eps, err := newFakeProvider(fake, 1, 3).Records(context.Background())
	require.NoError(t, err)

	assert.Equal(t, numberedEndpoints("example.com", 3), endpointSummary(eps))
}

func TestProviderRecordsAcceptsResponseWithoutLinks(t *testing.T) {
	tests := []struct {
		name        string
		nilResponse bool
		noLinks     bool
	}{
		{name: "no response", nilResponse: true},
		{name: "response without links", noLinks: true},
	}

	for _, tt := range tests {
		for _, workers := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s with %d workers", tt.name, workers), func(t *testing.T) {
				fake := &fakeDomains{
					zones:       []godo.Domain{{Name: "example.com"}},
					records:     map[string][]godo.DomainRecord{"example.com": numberedRecords(2)},
					nilResponse: tt.nilResponse,
					noLinks:     tt.noLinks,
				}

				eps, err := newFakeProvider(fake, 50, workers).Records(context.Background())
				require.NoError(t, err)

				assert.Equal(t, numberedEndpoints("example.com", 2), endpointSummary(eps))
			})
		}
	}
}

func TestProviderRecordsFailsWhenAPageFails(t *testing.T) {
	for _, workers := range []int{1, 3} {
		t.Run(fmt.Sprintf("%d workers", workers), func(t *testing.T) {
			fake := &fakeDomains{
				zones:          []godo.Domain{{Name: "example.com"}},
				records:        map[string][]godo.DomainRecord{"example.com": numberedRecords(4)},
				recordsErrPage: 3,
			}

			_, err := newFakeProvider(fake, 1, workers).Records(context.Background())

			assert.ErrorContains(t, err, "records page 3 of example.com failed")
		})
	}
}

func TestProviderApplyChangesSendsChangesToDigitalOcean(t *testing.T) {
	tests := []struct {
		name        string
		records     []godo.DomainRecord
		changes     *plan.Changes
		wantCreated []createdRecord
		wantEdited  []editedRecord
		wantDeleted []deletedRecord
	}{
		{
			name: "creates one record with the default TTL",
			changes: &plan.Changes{Create: []*endpoint.Endpoint{
				endpoint.NewEndpoint("new.example.com", endpoint.RecordTypeA, "1.2.3.4"),
			}},
			wantCreated: []createdRecord{{Domain: "example.com", Request: godo.DomainRecordEditRequest{
				Name: "new", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300,
			}}},
		},
		{
			name:    "updates one matching record in place",
			records: []godo.DomainRecord{{ID: 7, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300}},
			changes: &plan.Changes{UpdateNew: []*endpoint.Endpoint{
				endpoint.NewEndpointWithTTL("www.example.com", endpoint.RecordTypeA, 600, "1.2.3.4"),
			}},
			wantEdited: []editedRecord{{Domain: "example.com", ID: 7, Request: godo.DomainRecordEditRequest{
				Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 600,
			}}},
		},
		{
			name:    "deletes one matching record",
			records: []godo.DomainRecord{{ID: 9, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300}},
			changes: &plan.Changes{Delete: []*endpoint.Endpoint{
				endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeA, "1.2.3.4"),
			}},
			wantDeleted: []deletedRecord{{Domain: "example.com", ID: 9}},
		},
		{
			name: "deletes only the record whose target matches",
			records: []godo.DomainRecord{
				{ID: 1, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300},
				{ID: 2, Name: "www", Type: endpoint.RecordTypeA, Data: "5.6.7.8", TTL: 300},
			},
			changes: &plan.Changes{Delete: []*endpoint.Endpoint{
				endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeA, "5.6.7.8"),
			}},
			wantDeleted: []deletedRecord{{Domain: "example.com", ID: 2}},
		},
		{
			name: "skips endpoints outside the managed zones",
			changes: &plan.Changes{Create: []*endpoint.Endpoint{
				endpoint.NewEndpoint("host.example.org", endpoint.RecordTypeA, "1.1.1.1"),
			}},
		},
		{
			name: "keeps TXT data that looks like an MX target",
			changes: &plan.Changes{Create: []*endpoint.Endpoint{
				endpoint.NewEndpoint("example.com", endpoint.RecordTypeTXT, "10 mail.example.com"),
			}},
			wantCreated: []createdRecord{{Domain: "example.com", Request: godo.DomainRecordEditRequest{
				Name: "@", Type: endpoint.RecordTypeTXT, Data: "10 mail.example.com", TTL: 300,
			}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeDomains{
				zones:   []godo.Domain{{Name: "example.com"}},
				records: map[string][]godo.DomainRecord{"example.com": tt.records},
			}

			err := newFakeProvider(fake, 50, 1).ApplyChanges(context.Background(), tt.changes)
			require.NoError(t, err)

			assert.Equal(t, tt.wantCreated, fake.created)
			assert.Equal(t, tt.wantEdited, fake.edited)
			assert.Equal(t, tt.wantDeleted, fake.deleted)
		})
	}
}

func TestProviderApplyChangesUpdatesRecordsWhoseTargetMatchesExactly(t *testing.T) {
	tests := []struct {
		recordType string
		target     string
	}{
		{recordType: endpoint.RecordTypeNS, target: "ns1.example.com."},
		{recordType: "DNAME", target: "target.example.org."},
		{recordType: endpoint.RecordTypeTXT, target: "hello."},
		{recordType: endpoint.RecordTypeCNAME, target: "target.example.com."},
	}

	for _, tt := range tests {
		t.Run(tt.recordType, func(t *testing.T) {
			fake := &fakeDomains{
				zones: []godo.Domain{{Name: "example.com"}},
				records: map[string][]godo.DomainRecord{"example.com": {
					{ID: 5, Name: "www", Type: tt.recordType, Data: tt.target, TTL: 300},
				}},
			}
			changes := &plan.Changes{UpdateNew: []*endpoint.Endpoint{
				{DNSName: "www.example.com", RecordType: tt.recordType, Targets: endpoint.Targets{tt.target}},
			}}

			err := newFakeProvider(fake, 50, 1).ApplyChanges(context.Background(), changes)
			require.NoError(t, err)

			assert.Equal(t, []editedRecord{{Domain: "example.com", ID: 5, Request: godo.DomainRecordEditRequest{
				Name: "www", Type: tt.recordType, Data: tt.target, TTL: 300,
			}}}, fake.edited)
			assert.Empty(t, fake.created)
			assert.Empty(t, fake.deleted)
		})
	}
}

func TestProviderApplyChangesReportsFailedChangesAsSoftError(t *testing.T) {
	existing := []godo.DomainRecord{{ID: 3, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300}}
	www := endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeA, "1.2.3.4")
	apiErr := errors.New("api unavailable")

	tests := []struct {
		name    string
		fake    *fakeDomains
		changes *plan.Changes
	}{
		{
			name:    "failed create",
			fake:    &fakeDomains{createErr: apiErr},
			changes: &plan.Changes{Create: []*endpoint.Endpoint{www}},
		},
		{
			name:    "failed update",
			fake:    &fakeDomains{editErr: apiErr},
			changes: &plan.Changes{UpdateNew: []*endpoint.Endpoint{www}},
		},
		{
			name:    "failed delete",
			fake:    &fakeDomains{deleteErr: apiErr},
			changes: &plan.Changes{Delete: []*endpoint.Endpoint{www}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.fake.zones = []godo.Domain{{Name: "example.com"}}
			tt.fake.records = map[string][]godo.DomainRecord{"example.com": existing}

			err := newFakeProvider(tt.fake, 50, 1).ApplyChanges(context.Background(), tt.changes)

			require.Error(t, err)
			assert.ErrorIs(t, err, provider.SoftError)
			assert.ErrorContains(t, err, "api unavailable")
		})
	}
}

func TestProviderFailsWhenZonesCannotBeListed(t *testing.T) {
	fake := &fakeDomains{listErr: errors.New("list denied")}
	p := newFakeProvider(fake, 50, 1)

	_, err := p.Records(context.Background())
	assert.ErrorContains(t, err, "list denied")

	err = p.ApplyChanges(context.Background(), &plan.Changes{Create: []*endpoint.Endpoint{
		endpoint.NewEndpoint("new.example.com", endpoint.RecordTypeA, "1.2.3.4"),
	}})
	assert.ErrorContains(t, err, "list denied")
	assert.Empty(t, fake.created)
}

func TestProviderApplyChangesLogsPriorityOnlyForMX(t *testing.T) {
	hook := captureLogs(t)
	fake := &fakeDomains{
		zones: []godo.Domain{{Name: "example.com"}},
		records: map[string][]godo.DomainRecord{"example.com": {
			{ID: 1, Name: "a", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300},
			{ID: 2, Name: "t", Type: endpoint.RecordTypeTXT, Data: "hello", TTL: 300},
		}},
	}
	changes := &plan.Changes{
		Create: []*endpoint.Endpoint{
			endpoint.NewEndpoint("new-a.example.com", endpoint.RecordTypeA, "5.6.7.8"),
			endpoint.NewEndpoint("new-t.example.com", endpoint.RecordTypeTXT, "text"),
			endpoint.NewEndpoint("mail.example.com", endpoint.RecordTypeMX, "10 mx.example.com"),
		},
		UpdateNew: []*endpoint.Endpoint{
			endpoint.NewEndpoint("a.example.com", endpoint.RecordTypeA, "1.2.3.4"),
			endpoint.NewEndpoint("t.example.com", endpoint.RecordTypeTXT, "hello"),
		},
	}

	err := newFakeProvider(fake, 50, 1).ApplyChanges(context.Background(), changes)
	require.NoError(t, err)

	priorities := map[string]any{}
	for _, message := range []string{"Creating domain record", "Updating domain record"} {
		for _, entry := range logEntries(hook, message) {
			key := fmt.Sprintf("%s %s %s", message, entry.Data["dnsName"], entry.Data["recordType"])
			priorities[key] = entry.Data["priority"]
		}
	}
	assert.Equal(t, map[string]any{
		"Creating domain record new-a A":   nil,
		"Creating domain record new-t TXT": nil,
		"Creating domain record mail MX":   10,
		"Updating domain record a A":       nil,
		"Updating domain record t TXT":     nil,
	}, priorities)
}

func TestProviderApplyChangesWarnsAboutUnexpectedExistingRecords(t *testing.T) {
	www := endpoint.NewEndpoint("www.example.com", endpoint.RecordTypeA, "1.2.3.4")
	existing := []godo.DomainRecord{{ID: 3, Name: "www", Type: endpoint.RecordTypeA, Data: "1.2.3.4", TTL: 300}}

	tests := []struct {
		name       string
		records    []godo.DomainRecord
		changes    *plan.Changes
		message    string
		wantLogged bool
	}{
		{
			name:       "create over an existing record",
			records:    existing,
			changes:    &plan.Changes{Create: []*endpoint.Endpoint{www}},
			message:    "Preexisting records exist which should not exist for creation actions",
			wantLogged: true,
		},
		{
			name:    "create in an empty zone",
			changes: &plan.Changes{Create: []*endpoint.Endpoint{www}},
			message: "Preexisting records exist which should not exist for creation actions",
		},
		{
			name:       "update without an existing record",
			changes:    &plan.Changes{UpdateNew: []*endpoint.Endpoint{www}},
			message:    "Planning an update but no existing records found",
			wantLogged: true,
		},
		{
			name:    "update of an existing record",
			records: existing,
			changes: &plan.Changes{UpdateNew: []*endpoint.Endpoint{www}},
			message: "Planning an update but no existing records found",
		},
		{
			name:       "delete without an existing record",
			changes:    &plan.Changes{Delete: []*endpoint.Endpoint{www}},
			message:    "Records to delete not found",
			wantLogged: true,
		},
		{
			name:    "delete of an existing record",
			records: existing,
			changes: &plan.Changes{Delete: []*endpoint.Endpoint{www}},
			message: "Records to delete not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hook := captureLogs(t)
			fake := &fakeDomains{
				zones:   []godo.Domain{{Name: "example.com"}},
				records: map[string][]godo.DomainRecord{"example.com": tt.records},
			}

			err := newFakeProvider(fake, 50, 1).ApplyChanges(context.Background(), tt.changes)
			require.NoError(t, err)

			assert.Equal(t, tt.wantLogged, len(logEntries(hook, tt.message)) > 0)
		})
	}
}
