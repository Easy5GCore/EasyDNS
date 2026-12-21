// YAML in the Advanced editor: Monaco's YAML grammar for colour, and
// monaco-yaml (yaml-language-server in a worker) for completion, hover,
// validation, folding, the outline and formatting, driven by a JSON Schema
// per file that the catalog generates (GET /config/catalog/{project}/schema).
import "./env";
import * as monaco from "monaco-editor";
import { conf, language } from "monaco-editor/esm/vs/basic-languages/yaml/yaml.js";
import { configureMonacoYaml, type JSONSchema, type SchemasSettings } from "monaco-yaml";

// Prometheus reads YAML with yaml.v2 (YAML 1.1): yes/no/on/off are booleans too.
monaco.languages.setMonarchTokensProvider("yaml", {
  ...language,
  keywords: [...language.keywords, "yes", "Yes", "YES", "no", "No", "NO", "on", "On", "ON", "off", "Off", "OFF"],
});
const yaml = configureMonacoYaml(monaco, {
  enableSchemaRequest: false,
  validate: true,
  completion: true,
  hover: true,
  // The schema is generated in memory: no "Source:" link under each hover.
  hoverSchemaSource: false,
  format: { enable: true, printWidth: 120, proseWrap: "preserve" },
  schemas: [],
});
// Monaco's own YAML configuration adds indent-after-colon and offside folding.
monaco.languages.setLanguageConfiguration("yaml", conf);

const schemas = new Map<string, SchemasSettings>();
let pending: ReturnType<typeof setTimeout> | undefined;

/**
 * Sets the JSON Schema of the YAML model at modelUri (undefined removes
 * it). Each file gets its own schema URI, matched on the model's URI.
 */
export function setYamlSchema(modelUri: string, schema: unknown) {
  const have = schemas.get(modelUri);
  if (schema && typeof schema === "object") {
    if (have?.schema === schema) return;
    const path = monaco.Uri.parse(modelUri).path;
    schemas.set(modelUri, { uri: `easydns://schema${path}.json`, fileMatch: [modelUri], schema: schema as JSONSchema });
  } else if (have) schemas.delete(modelUri);
  else return;
  clearTimeout(pending);
  pending = setTimeout(() => void yaml.update({ schemas: [...schemas.values()] }), 0);
}
