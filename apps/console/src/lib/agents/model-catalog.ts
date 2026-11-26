import { llmModelOptions, type ModelCatalogEntry } from './schemas';

export type ModelSelectOption = {
  id: string;
  label: string;
  deprecated: boolean;
};

export type ModelSelectLabels = {
  defaultLabel: string;
  outOfCatalogLabel: (model: string) => string;
  deprecatedSuffix: string;
};

function optionLabel(entry: ModelCatalogEntry, deprecatedSuffix: string): ModelSelectOption {
  const name = entry.display_name ?? '';
  const base = name === '' ? entry.id : `${name} · ${entry.id}`;
  const deprecated = entry.deprecated === true;
  return {
    id: entry.id,
    label: deprecated ? `${base} ${deprecatedSuffix}` : base,
    deprecated,
  };
}

export function modelSelectOptions(args: {
  entries: readonly ModelCatalogEntry[];
  legacyModel: string | null;
  labels: ModelSelectLabels;
}): ModelSelectOption[] {
  const llmEntries = llmModelOptions(args.entries);
  const options: ModelSelectOption[] = [
    { id: '', label: args.labels.defaultLabel, deprecated: false },
  ];
  const legacyKnown = llmEntries.some((entry) => entry.id === args.legacyModel);
  if (args.legacyModel !== null && !legacyKnown) {
    options.push({
      id: args.legacyModel,
      label: args.labels.outOfCatalogLabel(args.legacyModel),
      deprecated: false,
    });
  }
  for (const entry of llmEntries) {
    options.push(optionLabel(entry, args.labels.deprecatedSuffix));
  }
  return options;
}
