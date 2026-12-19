/** True while typing: shortcuts must not fire. */
export function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable) return true;
  return /^M3E-(SELECT|SEARCH|FORM-FIELD|AUTOCOMPLETE)/.test(tag);
}
