package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"
)

func Send(ctx context.Context, socket string, c Call) Reply {
	if socket == "" {
		return Refuse("尚未启用本机管理通道")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
		}, DisableKeepAlives: true, DisableCompression: true,
	}
	httpClient := &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	b, e := json.Marshal(c)
	if e != nil {
		return Refuse("参数无法解析")
	}
	r, e := http.NewRequestWithContext(ctx, "POST", "http://guard/control", bytes.NewReader(b))
	if e != nil {
		return Refuse("管理请求无效")
	}
	r.GetBody = nil
	r.Header.Set("Content-Type", "application/json")
	res, e := httpClient.Do(r)
	if e != nil {
		return Unknown("本机管理通道未返回结果，请核实")
	}
	defer res.Body.Close()
	var reply Reply
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil || !member(reply.Result, "ok", "rejected", "unknown") {
		return Unknown("守护程序返回异常，请核实")
	}
	return reply
}
