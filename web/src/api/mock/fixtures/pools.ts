import type { Rng } from '../rng'

/** Sentences an agent writes between tool calls. Plain, specific, no filler. */
export const AGENT_SENTENCES = [
  'I read the spec first. Task 3 asks for an opaque cursor and a hard limit on page size.',
  'The chart already has a NetworkPolicy for this service, so I only need to add the new consumer to its ingress list.',
  'Two releases still read the old secret name. I will change both in the same commit so the deploy stays consistent.',
  'The failing test is not related to my change. It fails the same way on main, so I leave it alone and note it in the merge request.',
  'I found the cause: the values file renders the port as a string, and the chart expects an integer.',
  'Before I change anything I want to see how the other agents in this repository name their secrets.',
  'The pipeline is green. I am writing the merge request description now, with what I verified and what I did not.',
  'This needs a decision from you. Both options work, but they differ in how long old sessions stay readable.',
  'I ran the linter on the three files I touched. It reports nothing new.',
  'The diff is small on purpose: one value changed, one comment added, one lock file regenerated.',
  'Searching earlier notes turned up a decision from last week that says to keep the old name for one release.',
  'The worker restarted while I was running the tests, so I run them again from a clean checkout.',
  'The history endpoint returns at most 100 items. I cut the page at that limit and return the cursor of the last one.',
  'I could not reach the registry from the sandbox, so I checked the digest against the lock file instead.',
  'Everything on the checklist is done except the runbook. I will write that next.',
  'The change touches only deploy/registry. No other release reads these values.',
]

export const AGENT_SENTENCES_PL = [
  'Najpierw przeczytałem specyfikację. Zadanie trzecie wymaga nieprzezroczystego kursora i twardego limitu rozmiaru strony.',
  'Chart ma już politykę sieciową dla tej usługi, więc wystarczy dopisać nowego konsumenta do listy ruchu przychodzącego.',
  'Dwa wydania nadal czytają starą nazwę sekretu. Zmienię obie w jednym commicie, żeby wdrożenie zostało spójne.',
  'Test, który nie przechodzi, nie ma związku ze zmianą. Na gałęzi main wywala się tak samo, więc go zostawiam i opisuję w merge requeście.',
  'Zażółć gęślą jaźń: sprawdziłem też, czy ścieżki z polskimi znakami przechodzą przez cały potok bez zmian.',
]

export interface ToolSample {
  name: string
  input: Record<string, unknown>
  output: string
  live: string
}

const FILES = [
  'deploy/registry/values/registry.yaml',
  'deploy/ai/values/kagent/raw/agents.yaml',
  'charts/gallery/values.yaml',
  'code/history-service/internal/paging/cursor.go',
  'code/history-service/internal/paging/cursor_test.go',
  'deploy/monitoring/values/grafana.yaml',
  'docs/runbooks/registry-robot-rotation.md',
]

export function toolSample(rng: Rng): ToolSample {
  const file = rng.pick(FILES)
  const makers: (() => ToolSample)[] = [
    () => ({ name: 'Read', input: { file_path: file }, output: `${rng.int(20, 240)} lines read from ${file}`, live: `Reading ${file}` }),
    () => ({ name: 'Bash', input: { command: 'git status --short', description: 'Show changed files' }, output: ` M ${file}\n?? .scratchpad/notes.md`, live: 'Checking the working tree' }),
    () => ({ name: 'Bash', input: { command: 'go test ./internal/paging/...', description: 'Run the paging tests' }, output: `ok  \thistory-service/internal/paging\t${(rng.int(8, 40) / 10).toFixed(3)}s`, live: 'Running tests in history-service' }),
    () => ({ name: 'Edit', input: { file_path: file, old_string: 'limit: 50', new_string: 'limit: 100' }, output: `The file ${file} has been updated.`, live: `Editing ${file}` }),
    () => ({ name: 'mcp__gitlab__get_merge_request', input: { project: 'example-org/deploy', iid: 42 }, output: 'Merge request !42: open, pipeline passed, 0 unresolved discussions', live: 'Reading merge request 42' }),
    () => ({ name: 'mcp__rag__search', input: { query: 'registry robot account rotation', limit: 5 }, output: '3 results. Best match: "Registry robot tokens expire, rotate with the deploy job" (score 0.82)', live: 'Searching earlier notes' }),
    () => ({ name: 'mcp__sdd__task_update', input: { task: 'S-18/3', status: 'in_progress' }, output: 'Task S-18/3 is now in_progress', live: 'Updating the task' }),
    () => ({ name: 'Bash', input: { command: `grep -rn "registry-robot" deploys | head -20`, description: 'Find users of the robot secret' }, output: 'deploy/registry/values/registry.yaml:82:    secret: registry-robot-ci-old\ndeploy/gitlab-runner/values.yaml:41:  name: registry-robot-ci', live: 'Searching the repository' }),
  ]
  return rng.pick(makers)()
}

export const TITLE_WORDS_PL = [
  'Zażółć gęślą jaźń: przegląd konfiguracji sieciowej dla bardzo długiej nazwy usługi, która łamie układ listy',
  'Łódź, Wrocław i Gdańsk: ujednolicenie nazw sekretów w trzech przestrzeniach nazw jednocześnie',
]
