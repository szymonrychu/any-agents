import type { JsonSchema } from '../../types'
import type { CrdSchema } from './index'

const agentRef: JsonSchema = {
  type: 'object',
  description: 'An agent: namespace and name, both required.',
  required: ['namespace', 'name'],
  properties: { namespace: { type: 'string' }, name: { type: 'string' } },
}
const duration: JsonSchema = { type: 'string', description: 'A duration such as 30m or 4h.' }

const matrixGroup = 'matrix.example.com'

export const MatrixConnector: CrdSchema = {
  group: matrixGroup,
  version: 'v1alpha1',
  kind: 'MatrixConnector',
  plural: 'matrixconnectors',
  scope: 'Namespaced',
  spec: {
    type: 'object',
    properties: {
      defaultAgent: { ...agentRef, description: 'Answers in rooms without an agent of their own.' },
      defaultPolicy: { type: 'string', enum: ['Deny', 'Allow'], description: 'For a sender no rule matches.' },
      groupTrigger: { type: 'string', enum: ['Mention', 'All'], description: 'When the bot answers in a group.' },
      ownerRoomID: { type: 'string', description: 'Room that gets the owner\'s notices.' },
      preamble: { type: 'string', maxLength: 16384, description: 'Template that opens the first prompt of a session.' },
      turns: {
        type: 'object',
        properties: {
          runTimeout: { ...duration, description: 'Longest turn, when neither the room nor the agent sets one.' },
          maxNewSessions: { type: 'integer', minimum: 1, description: 'First turns at the same time.' },
          maxQueuedPerRoom: { type: 'integer', minimum: 1, description: 'Waiting messages per room.' },
        },
      },
      agents: {
        type: 'array',
        maxItems: 64,
        items: {
          type: 'object',
          required: ['namespace', 'name'],
          properties: { namespace: { type: 'string' }, name: { type: 'string' }, mayRequestRooms: { type: 'boolean' }, runTimeout: duration },
        },
      },
    },
  },
  status: { type: 'object' },
}

export const MatrixRoom: CrdSchema = {
  group: matrixGroup,
  version: 'v1alpha1',
  kind: 'MatrixRoom',
  plural: 'matrixrooms',
  scope: 'Namespaced',
  spec: {
    type: 'object',
    required: ['roomID'],
    properties: {
      roomID: { type: 'string', description: 'The id of the chat. It cannot change.' },
      description: { type: 'string', maxLength: 200, description: 'Your own label for the chat.' },
      agentRef,
      trigger: { type: 'string', enum: ['All', 'Mention'] },
      runTimeout: duration,
      paused: { type: 'boolean', description: 'Nothing is answered; messages are kept.' },
      agentsMayInitiate: { type: 'boolean' },
      agentsMaySendFiles: { type: 'boolean' },
      anonymizeNames: { type: 'boolean', description: 'The agent sees pseudonyms.' },
      agentAliases: { type: 'array', maxItems: 10, items: { type: 'string', maxLength: 64 }, description: 'Extra names that count as a mention.' },
    },
  },
  status: { type: 'object' },
}

export const MatrixAccessRule: CrdSchema = {
  group: matrixGroup,
  version: 'v1alpha1',
  kind: 'MatrixAccessRule',
  plural: 'matrixaccessrules',
  scope: 'Namespaced',
  spec: {
    type: 'object',
    required: ['list', 'kind', 'value'],
    properties: {
      list: { type: 'string', enum: ['Allow', 'Deny'] },
      kind: { type: 'string', enum: ['User', 'Facebook', 'Room', 'Alias', 'DisplayName'] },
      value: { type: 'string', minLength: 1, maxLength: 255 },
      note: { type: 'string', maxLength: 500 },
      preamble: { type: 'string', maxLength: 16384 },
    },
  },
  status: { type: 'object' },
}

export const Repository: CrdSchema = {
  group: 'console.example.com',
  version: 'v1alpha1',
  kind: 'Repository',
  plural: 'repositories',
  scope: 'Namespaced',
  spec: {
    type: 'object',
    required: ['url'],
    properties: { url: { type: 'string', description: 'Where the repository is cloned from.' }, defaultBranch: { type: 'string' } },
  },
  status: { type: 'object' },
}

export const RunPolicy: CrdSchema = {
  group: 'console.example.com',
  version: 'v1alpha1',
  kind: 'RunPolicy',
  plural: 'runpolicies',
  scope: 'Namespaced',
  spec: {
    type: 'object',
    properties: { maxRunning: { type: 'integer', minimum: 1, description: 'Runs at the same time.' }, maxPerDay: { type: 'integer', minimum: 1 } },
  },
  status: { type: 'object' },
}
