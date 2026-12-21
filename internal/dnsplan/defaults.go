package dnsplan

// Default is a fresh standalone plan: BIND answers and recurses on the
// loopback addresses only, validates DNSSEC, refuses zone transfers, and
// publishes its statistics on 127.0.0.1:8053 for the bind exporter. The
// plan has no zones; the setup wizard adds the listeners, clients and
// zones of the deployment.
func Default() Plan {
	return Plan{
		Schema: SchemaVersion,
		Server: Server{
			Listeners: []Listener{
				{Address: "127.0.0.1", Port: 53, Role: RoleBoth},
				{Address: "::1", Port: 53, Role: RoleBoth},
			},
			Recursion: Recursion{
				Enabled:          true,
				AllowRecursion:   []string{"localhost"},
				DNSSECValidation: "auto",
			},
			AllowTransfer: []string{"none"},
			Statistics: Statistics{
				Enabled: true,
				Address: "127.0.0.1",
				Port:    8053,
				Allow:   []string{"127.0.0.1"},
			},
		},
		Zones: []Zone{},
	}
}
