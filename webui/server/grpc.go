package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	service "github.com/p4gefau1t/trojan-go/api/service"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
	"google.golang.org/grpc"
)

func (c *Core) connect(port int) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, addr, grpc.WithInsecure(), grpc.WithBlock())
	if err != nil {
		c.mu.Lock()
		if c.cmd != nil {
			c.state.LastError = "gRPC 连接失败: " + err.Error()
		}
		c.mu.Unlock()
		c.app.hub.Broadcast("runtime:state", c.State())
		return
	}
	c.mu.Lock()
	if c.cmd == nil {
		c.mu.Unlock()
		_ = conn.Close()
		return
	}
	c.conn = conn
	c.client = service.NewTrojanServerServiceClient(conn)
	c.mu.Unlock()
	c.SyncUsers()
}

func (c *Core) grpcClient() service.TrojanServerServiceClient {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client
}

func (c *Core) ListStatuses(ctx context.Context) (map[string]*service.UserStatus, error) {
	client := c.grpcClient()
	if client == nil {
		return nil, errors.New("核心 gRPC 未就绪")
	}
	stream, err := client.ListUsers(ctx, &service.ListUsersRequest{})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*service.UserStatus)
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if resp.Status != nil && resp.Status.User != nil {
			out[resp.Status.User.Hash] = resp.Status
		}
	}
}

func (c *Core) SetUser(op service.SetUsersRequest_Operation, hash string, ipLimit int, up, down uint64, traffic *service.Traffic) error {
	client := c.grpcClient()
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := client.SetUsers(ctx)
	if err != nil {
		return err
	}
	status := &service.UserStatus{
		User:         &service.User{Hash: hash},
		IpLimit:      int32(ipLimit),
		SpeedLimit:   &service.Speed{DownloadSpeed: down, UploadSpeed: up},
		TrafficTotal: traffic,
	}
	if err := stream.Send(&service.SetUsersRequest{Operation: op, Status: status}); err != nil {
		return err
	}
	if err := stream.CloseSend(); err != nil {
		return err
	}
	_, err = stream.Recv()
	return err
}

func (c *Core) AddUser(client shared.Client) error {
	return c.SetUser(service.SetUsersRequest_Add, client.Hash, client.IPLimit, client.SpeedLimitUp, client.SpeedLimitDown, &service.Traffic{})
}

func (c *Core) ModifyUser(hash string, ipLimit int, up, down uint64) error {
	return c.SetUser(service.SetUsersRequest_Modify, hash, ipLimit, up, down, nil)
}

func (c *Core) ChangeUser(oldHash, newHash string) error {
	clients, err := c.app.store.Clients()
	if err != nil {
		return err
	}
	var target *shared.Client
	for i := range clients {
		if clients[i].Hash == newHash {
			target = &clients[i]
			break
		}
	}
	if target == nil {
		return errors.New("客户端不存在: " + newHash)
	}
	if c.grpcClient() == nil {
		return nil
	}
	_ = c.DeleteUser(oldHash)
	traffic := &service.Traffic{
		DownloadTraffic: uint64(max(target.Download, 0)),
		UploadTraffic:   uint64(max(target.Upload, 0)),
	}
	if err := c.SetUser(service.SetUsersRequest_Add, newHash, target.IPLimit, target.SpeedLimitUp, target.SpeedLimitDown, traffic); err != nil {
		return err
	}
	return c.SetUser(service.SetUsersRequest_Modify, newHash, target.IPLimit, target.SpeedLimitUp, target.SpeedLimitDown, traffic)
}

func (c *Core) DeleteUser(hash string) error {
	return c.SetUser(service.SetUsersRequest_Delete, hash, 0, 0, 0, nil)
}

func (c *Core) ResetUser(hash string) error {
	clients, err := c.app.store.Clients()
	if err != nil {
		return err
	}
	for _, cl := range clients {
		if cl.Hash == hash {
			return c.SetUser(service.SetUsersRequest_Modify, hash, cl.IPLimit, cl.SpeedLimitUp, cl.SpeedLimitDown, &service.Traffic{})
		}
	}
	return nil
}

func (c *Core) SyncUsers() {
	clients, err := c.app.store.Clients()
	if err != nil {
		return
	}
	for _, cl := range clients {
		_ = c.SetUser(service.SetUsersRequest_Modify, cl.Hash, cl.IPLimit, cl.SpeedLimitUp, cl.SpeedLimitDown, nil)
	}
}
