package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"

	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrProxyGroupInvalid        = app.BadRequest("PROXY_GROUP_INVALID", "请检查代理组、节点地址和认证信息")
	ErrProxyGroupConflict       = app.Conflict("PROXY_GROUP_CONFLICT", "名称或节点重复、配置已变更或仍在使用，请刷新后重试")
	ErrProxyGroupInUse          = app.Conflict("PROXY_GROUP_IN_USE", "请先解除账号关联或重置节点会话绑定")
	ErrInferenceExitUnavailable = errors.New("inference_exit_unavailable")
	proxyHostLabel              = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

type ProxyGroup struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Notes    string      `json:"notes"`
	Enabled  bool        `json:"enabled"`
	Revision int64       `json:"revision"`
	Accounts int         `json:"accounts"`
	Nodes    []ProxyNode `json:"nodes"`
}

type ProxyNode struct {
	ID           int64  `json:"id"`
	GroupID      int64  `json:"group_id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	Enabled      bool   `json:"enabled"`
	HasPassword  bool   `json:"has_password"`
	Encrypted    string `json:"-"`
	BindingEpoch int64  `json:"-"`
	Bindings     int    `json:"bindings"`
	Active       int    `json:"active"`
}

type ProxyNodeInput struct {
	ProxyNode
	Password      string `json:"password"`
	ClearPassword bool   `json:"clear_password"`
}

type ProxyAssignment struct {
	GroupID   int64 `json:"group_id"`
	Supported bool  `json:"supported"`
}

type ProxyIdentity struct {
	Session, Previous  string
	UnverifiedPrevious bool
}

type ProxyLease struct {
	Node       ProxyNode
	Assignment string
	Release    func()
}

type ProxyGroupStore interface {
	List(context.Context) ([]ProxyGroup, error)
	SaveGroup(context.Context, *ProxyGroup) error
	DeleteGroup(context.Context, int64, int64) error
	Node(context.Context, int64, int64) (*ProxyNode, error)
	SaveNodes(context.Context, int64, int64, []ProxyNode) error
	RemoveNode(context.Context, int64, int64, int64, bool) error
	Assignments(context.Context, []int64) (map[int64]ProxyAssignment, error)
	Assign(context.Context, []int64, int64) error
	Assigned(context.Context, int64) (bool, error)
	AssignedNode(context.Context, int64, string, int64) (*ProxyNode, error)
	Acquire(context.Context, int64, ProxyIdentity) (*ProxyLease, error)
	BindResponse(context.Context, string, string, int64, int64) error
}

type ProxyGroupService struct {
	store   ProxyGroupStore
	secrets SecretEncryptor
	probe   ProxyExitInfoProber
}

func NewProxyGroupService(store ProxyGroupStore, secrets SecretEncryptor, probe ProxyExitInfoProber) *ProxyGroupService {
	return &ProxyGroupService{store, secrets, probe}
}

func (s *ProxyGroupService) List(ctx context.Context) ([]ProxyGroup, error) {
	return s.store.List(ctx)
}

func (s *ProxyGroupService) SaveGroup(ctx context.Context, g *ProxyGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.ID < 0 || g.Name == "" || len([]rune(g.Name)) > 120 || len(g.Notes) > 4000 {
		return ErrProxyGroupInvalid
	}
	return s.store.SaveGroup(ctx, g)
}

func (s *ProxyGroupService) DeleteGroup(ctx context.Context, g, rev int64) error {
	return s.store.DeleteGroup(ctx, g, rev)
}

func validProxyNodeHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !proxyHostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (s *ProxyGroupService) SaveNodes(ctx context.Context, g, rev int64, inputs []ProxyNodeInput) error {
	if len(inputs) == 0 || len(inputs) > 500 {
		return ErrProxyGroupInvalid
	}
	nodes := make([]ProxyNode, 0, len(inputs))
	for _, in := range inputs {
		n := in.ProxyNode
		n.GroupID = g
		n.Encrypted = ""
		n.Name = strings.TrimSpace(n.Name)
		n.Host = strings.ToLower(strings.TrimSpace(n.Host))
		if ip := net.ParseIP(n.Host); ip != nil {
			n.Host = ip.String()
		}
		if n.ID < 0 || n.Name == "" || len([]rune(n.Name)) > 120 || !validProxyNodeHost(n.Host) || n.Port < 1 || n.Port > 65535 || len(n.Username) > 512 || len(in.Password) > 1024 || (in.ClearPassword && in.Password != "") {
			return ErrProxyGroupInvalid
		}
		switch n.Protocol {
		case "http", "https", "socks5", "socks5h":
		default:
			return ErrProxyGroupInvalid
		}
		if n.ID != 0 {
			if len(inputs) > 1 {
				return ErrProxyGroupInvalid
			}
			old, err := s.store.Node(ctx, g, n.ID)
			if err != nil {
				return err
			}
			if old == nil {
				return ErrProxyGroupInvalid
			}
			if in.Password == "" && !in.ClearPassword && old.Encrypted != "" {
				if old.Host != n.Host || old.Port != n.Port || old.Protocol != n.Protocol || old.Username != n.Username {
					return app.BadRequest("PROXY_PASSWORD_REQUIRED", "更改地址、协议或用户名时请重新输入密码或清除认证")
				}
				n.Encrypted = old.Encrypted
			}
		}
		if in.ClearPassword {
			n.Username = ""
		}
		if in.Password != "" {
			var err error
			n.Encrypted, err = s.secrets.Encrypt(in.Password)
			if err != nil {
				return ErrInferenceExitUnavailable
			}
		}
		if (n.Username == "") != (n.Encrypted == "") {
			return ErrProxyGroupInvalid
		}
		nodes = append(nodes, n)
	}
	return s.store.SaveNodes(ctx, g, rev, nodes)
}

func (s *ProxyGroupService) RemoveNode(ctx context.Context, g, id, rev int64, reset bool) error {
	return s.store.RemoveNode(ctx, g, id, rev, reset)
}

func (s *ProxyGroupService) nodeURL(n ProxyNode) (string, error) {
	if !validProxyNodeHost(n.Host) || n.Port < 1 || n.Port > 65535 || (n.Username == "") != (n.Encrypted == "") {
		return "", ErrInferenceExitUnavailable
	}
	proxy := Proxy{Protocol: n.Protocol, Host: n.Host, Port: n.Port, Username: n.Username}
	if n.Encrypted != "" {
		secret, err := s.secrets.Decrypt(n.Encrypted)
		if err != nil || secret == "" {
			return "", ErrInferenceExitUnavailable
		}
		proxy.Password = secret
	}
	return proxy.URL(), nil
}

func (s *ProxyGroupService) Test(ctx context.Context, g, id int64) (int64, error) {
	n, err := s.store.Node(ctx, g, id)
	if err != nil {
		return 0, err
	}
	if n == nil {
		return 0, ErrProxyGroupInvalid
	}
	address, err := s.nodeURL(*n)
	if err != nil {
		return 0, err
	}
	_, latency, err := s.probe.ProbeProxy(ctx, address)
	if err != nil {
		return 0, app.BadRequest("PROXY_PROBE_FAILED", "代理连通性检测失败")
	}
	return latency, nil
}

func (s *ProxyGroupService) ProxyAssignments(ctx context.Context, ids []int64) (map[int64]ProxyAssignment, error) {
	return s.store.Assignments(ctx, ids)
}

func (s *ProxyGroupService) SetProxyAssignments(ctx context.Context, ids []int64, g int64) error {
	if len(ids) == 0 || len(ids) > 5000 || g < 0 {
		return ErrProxyGroupInvalid
	}
	if g != 0 {
		assignments, err := s.ProxyAssignments(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !assignments[id].Supported {
				return app.BadRequest("PROXY_ACCOUNT_UNSUPPORTED", fmt.Sprintf("账号 %d 不是 OpenAI OAuth 账号", id))
			}
		}
	}
	return s.store.Assign(ctx, ids, g)
}
