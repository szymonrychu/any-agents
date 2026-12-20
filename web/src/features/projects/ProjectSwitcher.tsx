import { GLOBAL_PROJECT, useProjects } from "@/api";
import { IconButton, Menu, MenuItem, RailTile } from "@/ui";

export function ProjectSwitcher({ bar = false }: { bar?: boolean }) {
  const { projects, chosen, choose } = useProjects();
  if (!chosen) return null;
  const label = chosen === GLOBAL_PROJECT ? "Global" : (projects.find((p) => p.id === chosen)?.title ?? chosen);
  const icon = chosen === GLOBAL_PROJECT ? "hub" : "folder";
  const trigger = bar ? <IconButton icon={icon} label={`Project, ${label}`} /> : <RailTile label={label} aria-label={`Project, ${label}`} icon={icon} />;
  return (
    <Menu trigger={trigger}>
      {projects.map((p) => (
        <MenuItem key={p.id} icon={p.id === chosen ? "check" : undefined} onSelect={() => choose(p.id)}>
          {p.title}
        </MenuItem>
      ))}
      <MenuItem icon={chosen === GLOBAL_PROJECT ? "check" : "hub"} onSelect={() => choose(GLOBAL_PROJECT)}>
        Global
      </MenuItem>
    </Menu>
  );
}
