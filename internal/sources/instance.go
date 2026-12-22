package sources

import "context"

// InstanceID is this EasyDNS's instance ID, made on first use. An EasyDNS
// HA pair shares it through the replicated database.
func (s *Service) InstanceID(ctx context.Context) (string, error) { return s.instanceID(ctx) }
