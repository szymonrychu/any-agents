import { useTenants } from "@/api";
import type { ServiceRoot } from "@/api";
import { Select } from "@/ui";

export function TenantPicker({ service }: { service: ServiceRoot }) {
  const { tenants, chosen, choose } = useTenants(service);
  if (tenants.length < 2) return null;
  return <Select label="Tenant" value={chosen} onChange={choose} options={tenants.map((t) => ({ value: t, label: t }))} />;
}
