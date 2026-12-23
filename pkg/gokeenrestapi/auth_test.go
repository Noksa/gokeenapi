package gokeenrestapi

import (
	"context"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/noksa/gokeenapi/pkg/config"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Keenetic HTTP login", func() {
	AfterEach(CleanupTestConfig)

	It("finishes x-ndw4 and does not send the old proof", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("ndw4", "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		Expect(Common.performAuth(testAuthClient())).To(Succeed())
		Expect(router.httpAuth.ndw2Posts).To(BeZero())
		Expect(router.httpAuth.ndw4Finished).To(BeTrue())
	})

	It("uses x-ndw2 when x-ndw4 is advertised but does not start", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("fallback", "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		Expect(Common.performAuth(testAuthClient())).To(Succeed())
		Expect(router.httpAuth.ndw2Posts).To(Equal(1))
		Expect(router.httpAuth.ndw4Finished).To(BeFalse())
	})

	It("uses x-ndw2 when the router does not advertise x-ndw4", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("ndw2", "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		Expect(Common.performAuth(testAuthClient())).To(Succeed())
		Expect(router.httpAuth.ndw2Posts).To(Equal(1))
	})

	It("does not retry x-ndw2 when phase 1 returns an error object", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("rejected", "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		err := Common.performAuth(testAuthClient())
		Expect(err).To(MatchError(ContainSubstring("authentication failed")))
		Expect(router.httpAuth.ndw2Posts).To(BeZero())
	})

	DescribeTable("rejects an unusable x-ndw4 response without retrying x-ndw2", func(mode string) {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth(mode, "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		err := Common.performAuth(testAuthClient())
		Expect(err).To(HaveOccurred())
		Expect(router.httpAuth.ndw2Posts).To(BeZero())

		session, err := Common.NewMonitoringSession(config.Cfg.Keenetic, time.Second)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.authenticate(context.Background())).NotTo(Succeed())
		Expect(session.cookie).To(BeEmpty())
		Expect(router.httpAuth.ndw2Posts).To(BeZero())
	},
		Entry("invalid base64 challenge", "invalid-base64"),
		Entry("invalid JSON challenge", "invalid-json"),
		Entry("HTTP server error", "server-error"),
		Entry("error in a successful final response", "final-error"),
	)

	DescribeTable("authenticates and reuses an isolated monitoring session", func(mode string) {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth(mode, "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)
		session, err := Common.NewMonitoringSession(config.Cfg.Keenetic, time.Second)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(Common.writeAuthCookie("session=cli-cookie")).To(Succeed())

		for range 2 {
			results := session.Read(context.Background(), []MonitoringQuery{{Path: "/rci/show/version"}})
			Expect(results).To(HaveLen(1))
			Expect(results[0].Err).NotTo(HaveOccurred())
		}
		cookie, err := Common.getAuthCookie()
		Expect(err).NotTo(HaveOccurred())
		Expect(cookie).To(Equal("session=cli-cookie"))
		router.mu.RLock()
		defer router.mu.RUnlock()
		if mode == "fallback" {
			Expect(router.httpAuth.getCookies).To(Equal([]string{"", ""}))
		} else {
			Expect(router.httpAuth.getCookies).To(Equal([]string{""}))
		}
	},
		Entry("x-ndw4", "ndw4"),
		Entry("advertised but not started", "fallback"),
		Entry("x-ndw2 only", "ndw2"),
	)

	It("sends the x-ndw2 fallback with an empty cookie on the wire", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("fallback", "password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)
		Expect(Common.writeAuthCookie("session=old-session")).To(Succeed())

		Expect(Common.performAuth(testAuthClient())).To(Succeed())
		router.mu.RLock()
		defer router.mu.RUnlock()
		Expect(router.httpAuth.getCookies).To(Equal([]string{"session=old-session", ""}))
		Expect(router.httpAuth.ndw2Posts).To(Equal(1))
	})

	It("does not retry x-ndw2 after a wrong x-ndw4 proof", func() {
		var router *MockRouter
		server := SetupMockRouterForTest(WithHTTPAuth("ndw4", "other-password"), func(m *MockRouter) { router = m })
		DeferCleanup(server.Close)

		err := Common.performAuth(testAuthClient())
		Expect(err).To(MatchError(ContainSubstring("authentication failed")))
		Expect(router.httpAuth.ndw2Posts).To(BeZero())
	})
})

func testAuthClient() *resty.Client {
	GinkgoHelper()
	client, err := Common.GetApiClient()
	Expect(err).NotTo(HaveOccurred())
	return client
}
