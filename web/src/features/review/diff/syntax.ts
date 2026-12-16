// Loaded lazily from DiffView: refractor with the languages we meet in infrastructure repositories.
import { refractor } from "refractor/core";
import bash from "refractor/bash";
import csharp from "refractor/csharp";
import css from "refractor/css";
import docker from "refractor/docker";
import go from "refractor/go";
import hcl from "refractor/hcl";
import ini from "refractor/ini";
import java from "refractor/java";
import javascript from "refractor/javascript";
import json from "refractor/json";
import jsx from "refractor/jsx";
import makefile from "refractor/makefile";
import markdown from "refractor/markdown";
import markup from "refractor/markup";
import python from "refractor/python";
import rust from "refractor/rust";
import sql from "refractor/sql";
import toml from "refractor/toml";
import tsx from "refractor/tsx";
import typescript from "refractor/typescript";
import yaml from "refractor/yaml";

for (const lang of [bash, csharp, css, docker, go, hcl, ini, java, javascript, json, jsx, makefile, markdown, markup, python, rust, sql, toml, tsx, typescript, yaml]) {
  refractor.register(lang);
}

/** The shape react-diff-view's tokenizer wants: highlight(text, language) returns a list of nodes. */
export const highlighter = {
  highlight(text: string, language: string) {
    return refractor.highlight(text, language).children;
  },
};

export function supports(language: string): boolean {
  return refractor.registered(language);
}
