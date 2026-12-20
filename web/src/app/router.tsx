import {
  Outlet,
  createRootRoute,
  createRoute,
  createRouter,
  lazyRouteComponent,
  redirect,
} from "@tanstack/react-router";
import { NotFound, Pending, RouteError } from "./RouteError";
import { Shell } from "./Shell";

const root = createRootRoute({ component: Shell, errorComponent: RouteError, notFoundComponent: NotFound });

const dashboard = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "/", component: lazyRouteComponent(() => import("@/features/dashboard")) });

const agents = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "agents", validateSearch: (s: Record<string, unknown>): { agent?: string } => (typeof s.agent === "string" && s.agent !== "" ? { agent: s.agent } : {}), component: lazyRouteComponent(() => import("@/features/agents")) });
const agentsIndex = createRoute({ getParentRoute: () => agents, errorComponent: RouteError, path: "/", component: () => null });
const session = createRoute({ getParentRoute: () => agents, errorComponent: RouteError, path: "$sessionId", component: lazyRouteComponent(() => import("@/features/agents/session")) });
const review = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "agents/$sessionId/review", validateSearch: (s: Record<string, unknown>): { change?: string } => (typeof s.change === "string" ? { change: s.change } : {}), component: lazyRouteComponent(() => import("@/features/review")) });

const approval = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "approvals/$id", component: lazyRouteComponent(() => import("@/features/decisions/address"), "ApprovalAddress") });
const run = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "runs/$id", component: lazyRouteComponent(() => import("@/features/decisions/address"), "RunAddress") });

const messages = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "messages", component: lazyRouteComponent(() => import("@/features/messages")) });
const messagesIndex = createRoute({ getParentRoute: () => messages, errorComponent: RouteError, path: "/", component: () => null });
const messagesChannel = createRoute({ getParentRoute: () => messages, errorComponent: RouteError, path: "$channel", component: () => null });

const webhooks = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "webhooks", component: lazyRouteComponent(() => import("@/features/webhooks")) });
const webhooksIndex = createRoute({ getParentRoute: () => webhooks, errorComponent: RouteError, path: "/", component: () => null });
const webhook = createRoute({ getParentRoute: () => webhooks, errorComponent: RouteError, path: "$name", component: lazyRouteComponent(() => import("@/features/webhooks/detail")) });

const schedules = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "schedules", component: lazyRouteComponent(() => import("@/features/schedules")) });
const schedulesIndex = createRoute({ getParentRoute: () => schedules, errorComponent: RouteError, path: "/", component: () => null });
const schedule = createRoute({ getParentRoute: () => schedules, errorComponent: RouteError, path: "$name", component: lazyRouteComponent(() => import("@/features/schedules/detail")) });

const rag = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "rag", component: lazyRouteComponent(() => import("@/features/rag")) });
const ragIndex = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "/", component: () => null });
const ragSearch = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "search", component: () => null });
const ragGraph = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "graph", beforeLoad: ({ location }) => { throw redirect({ href: `/rag${location.searchStr}` }); } });
const ragCollections = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "collections", component: () => null });
const ragCollection = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "collections/$collection", component: lazyRouteComponent(() => import("@/features/rag/collections"), "CollectionPage") });
const ragMeta = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "meta", component: () => null });
const ragJobs = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "jobs", component: () => null });
const ragJob = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "jobs/$id", component: lazyRouteComponent(() => import("@/features/rag/jobs"), "JobPage") });
const ragDocument = createRoute({ getParentRoute: () => rag, errorComponent: RouteError, path: "$collection/$", component: lazyRouteComponent(() => import("@/features/rag/document")) });
const skills = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "skills", component: lazyRouteComponent(() => import("@/features/skills")) });
const skillsIndex = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "/", component: () => null });
const skillsGraph = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "graph", beforeLoad: ({ location }) => { throw redirect({ href: `/skills${location.searchStr}` }); } });
const skillsList = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "list", component: () => null });
const skillsHistory = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "history", component: () => null });
const skillsDeleted = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "deleted", component: () => null });
const skill = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "$name", component: lazyRouteComponent(() => import("@/features/skills/skill")) });
const skillTab = createRoute({ getParentRoute: () => skills, errorComponent: RouteError, path: "$name/$tab", component: lazyRouteComponent(() => import("@/features/skills/skill")) });
const plugins = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "plugins", component: lazyRouteComponent(() => import("@/features/plugins")) });
const pluginsIndex = createRoute({ getParentRoute: () => plugins, errorComponent: RouteError, path: "/", component: () => null });
const plugin = createRoute({ getParentRoute: () => plugins, errorComponent: RouteError, path: "$id", component: lazyRouteComponent(() => import("@/features/plugins"), "PluginDetail") });
const specifications = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "specifications", component: lazyRouteComponent(() => import("@/features/specifications")) });
const specificationsIndex = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "/", component: () => null });
const specificationsList = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "list", component: () => null });
const specificationsTasks = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "tasks", component: () => null });
const specificationsTask = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "tasks/$id", component: lazyRouteComponent(() => import("@/features/specifications/tasks"), "TaskPage") });
const specificationsHistory = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "history", component: () => null });
const specification = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "$spec", component: lazyRouteComponent(() => import("@/features/specifications/spec")) });
const specificationSection = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "$spec/s/$section", component: lazyRouteComponent(() => import("@/features/specifications/spec")) });
const specificationDoc = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "$spec/docs/$kind", component: lazyRouteComponent(() => import("@/features/specifications/outline")) });
const specificationApprovals = createRoute({ getParentRoute: () => specifications, errorComponent: RouteError, path: "$spec/approvals", component: lazyRouteComponent(() => import("@/features/specifications/approvals")) });

const settings = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "settings", component: lazyRouteComponent(() => import("@/features/settings")) });
const settingsIndex = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "/", component: () => null });
const appearance = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "appearance", component: lazyRouteComponent(() => import("@/features/appearance")) });
const settingsKind = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "$kind", component: lazyRouteComponent(() => import("@/features/settings/kind")) });
const agentTools = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "agent-tools", component: lazyRouteComponent(() => import("@/features/settings/agent-tools")) });
const projectsSettings = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "projects", component: lazyRouteComponent(() => import("@/features/settings/projects")) });
const alerts = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "alerts", component: lazyRouteComponent(() => import("@/features/settings/alerts")) });
const queueSettings = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "queue", component: lazyRouteComponent(() => import("@/features/queue/settings")) });
const activity = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "activity", component: lazyRouteComponent(() => import("@/features/queue/activity")) });
const matrix = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "matrix", component: lazyRouteComponent(() => import("@/features/matrix")) });
const settingsObject = createRoute({ getParentRoute: () => settings, errorComponent: RouteError, path: "$kind/$namespace/$name", component: lazyRouteComponent(() => import("@/features/settings/object")) });

const queue = createRoute({ getParentRoute: () => root, errorComponent: RouteError, path: "queue", component: lazyRouteComponent(() => import("@/features/queue")) });

const routeTree = root.addChildren([
  dashboard,
  agents.addChildren([agentsIndex, session]),
  review,
  approval,
  run,
  messages.addChildren([messagesIndex, messagesChannel]),
  webhooks.addChildren([webhooksIndex, webhook]),
  schedules.addChildren([schedulesIndex, schedule]),
  rag.addChildren([ragIndex, ragGraph, ragSearch, ragCollections, ragCollection, ragMeta, ragJobs, ragJob, ragDocument]),
  skills.addChildren([skillsIndex, skillsGraph, skillsList, skillsHistory, skillsDeleted, skill, skillTab]),
  plugins.addChildren([pluginsIndex, plugin]),
  specifications.addChildren([specificationsIndex, specificationsList, specificationsTasks, specificationsTask, specificationsHistory, specification, specificationSection, specificationApprovals, specificationDoc]),
  settings.addChildren([settingsIndex, appearance, alerts, agentTools, projectsSettings, matrix, queueSettings, activity, settingsKind, settingsObject]),
  queue,
]);

export const router = createRouter({
  routeTree,
  defaultPreload: "intent",
  defaultPendingMs: 300,
  defaultPendingComponent: Pending,
  defaultErrorComponent: RouteError,
  defaultNotFoundComponent: NotFound,
  scrollRestoration: false,
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

export { Outlet };
