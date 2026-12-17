const SIMPLE = /^\^?\[([^\]]+)\](?:[+*]|\{\d*,?\d*\})?\$?$/;

function join(parts: string[]): string {
  return parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}` : (parts[0] ?? "");
}

/** The rule of a common pattern in words, for the error after a bad value. The pattern itself is the last resort. */
export function patternWords(pattern: string): string {
  if (/^\^?https\?:\/\//.test(pattern)) return "Use an http or https address";
  if (/^\^?https:\/\//.test(pattern)) return "Use an https address";
  if (/\]\+?\)?\/\(?\[/.test(pattern) || /^\^?\[[^\]]+\]\+\/\[/.test(pattern)) return "Use the form namespace/name";
  const m = SIMPLE.exec(pattern);
  if (m) {
    const set = m[1]!;
    const parts: string[] = [];
    let rest = set;
    const take = (re: RegExp, word: string) => {
      if (re.test(rest)) {
        parts.push(word);
        rest = rest.replace(re, "");
      }
    };
    take(/a-zA-Z|A-Za-z/, "letters");
    take(/a-z/, "lowercase letters");
    take(/A-Z/, "capital letters");
    take(/0-9/, "digits");
    take(/\\?\./, "dot");
    take(/\\?_/, "underscore");
    take(/\\?-/, "dash");
    if (parts.length > 0 && rest === "") return `Use only ${join(parts)}`;
  }
  if (pattern.includes("[a-z0-9]")) return "Use lowercase letters, digits, dash and dot";
  return `Does not match the required format (${pattern})`;
}
