/** What each placeholder says. Where its tool lives comes from the system description, never from the source. */
export const MODULE_TEXT = {
  rag: { name: "RAG", sentence: "Search and manage the knowledge the agents read." },
  skills: { name: "Skills", sentence: "Skills the agents can use, and where they come from." },
  specs: { name: "Specifications", sentence: "Specs, plans and tasks, and the decisions that wait for you." },
} as const;

export const APP_NAME = "any-agents";
