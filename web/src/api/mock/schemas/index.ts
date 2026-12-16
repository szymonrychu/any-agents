import type { JsonSchema } from '../../types'
import Agent from './Agent.json'
import AgentTemplate from './AgentTemplate.json'
import EgressPolicy from './EgressPolicy.json'
import Harness from './Harness.json'
import ModelConfig from './ModelConfig.json'
import RemoteMCPServer from './RemoteMCPServer.json'
import { MatrixAccessRule, MatrixConnector, MatrixRoom, Repository, RunPolicy } from './extra'

export interface CrdSchema {
  group: string
  version: string
  kind: string
  plural: string
  scope: 'Namespaced' | 'Cluster'
  spec: JsonSchema
  status: JsonSchema | null
}

/** CRD schemas of kagent v1alpha3, copied from the cluster on 2026-12-16. */
export const CRD_SCHEMAS: Record<string, CrdSchema> = {
  Agent: Agent as unknown as CrdSchema,
  AgentTemplate: AgentTemplate as unknown as CrdSchema,
  Harness: Harness as unknown as CrdSchema,
  ModelConfig: ModelConfig as unknown as CrdSchema,
  RemoteMCPServer: RemoteMCPServer as unknown as CrdSchema,
  EgressPolicy: EgressPolicy as unknown as CrdSchema,
  MatrixConnector,
  MatrixRoom,
  MatrixAccessRule,
  Repository,
  RunPolicy,
}
