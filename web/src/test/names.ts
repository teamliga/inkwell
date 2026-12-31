// jsdom's accessible names drop the spaces between the nested parts of an
// element's text, which a browser keeps: match with or without them.
export const named = (...parts: string[]) => new RegExp(`^${parts.map((p) => p.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("\\s*")}$`);
