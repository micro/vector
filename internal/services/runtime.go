package services

import (
	"database/sql"
	"go-micro.dev/v6/client"
	"go-micro.dev/v6/registry"
	"go-micro.dev/v6/server"
	"go-micro.dev/v6/service"
)

// Runtime runs independent RPC services in one process with shared discovery.
type Runtime struct {
	Client   client.Client
	services []service.Service
}

func Start(db *sql.DB, approval Approval) (*Runtime, error) {
	reg := registry.NewMemoryRegistry()
	rt := &Runtime{Client: client.NewClient(client.Registry(reg), client.ContentType("application/json"))}
	for _, item := range []struct {
		name    string
		handler any
	}{
		{"vector.rides", &Rides{DB: db, Approval: approval}},
		{"vector.fleet", &Fleet{DB: db}},
		{"vector.support", &Support{DB: db, Approval: approval}},
	} {
		srv := server.NewServer(server.Name(item.name), server.Address("127.0.0.1:0"), server.Registry(reg))
		svc := service.New(service.Name(item.name), service.Server(srv), service.Client(rt.Client), service.Registry(reg))
		if err := svc.Handle(item.handler); err != nil {
			rt.Close()
			return nil, err
		}
		if err := svc.Start(); err != nil {
			_ = svc.Stop()
			rt.Close()
			return nil, err
		}
		rt.services = append(rt.services, svc)
	}
	return rt, nil
}
func (r *Runtime) Close() {
	for i := len(r.services) - 1; i >= 0; i-- {
		_ = r.services[i].Stop()
	}
}
