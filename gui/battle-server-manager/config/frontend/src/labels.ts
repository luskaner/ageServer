export type SectionKey = "identity" | "network" | "certificates" | "executable" | "ports";

export const SECTION_LABELS: Record<SectionKey, string> = {
  identity: "Identity",
  network: "Network",
  certificates: "Certificates",
  executable: "Executable",
  ports: "Ports",
};

export const SECTION_SUBTITLES: Record<SectionKey, string> = {
  identity: "The name and region this battle server announces.",
  network: "The address the server advertises to clients.",
  certificates: "Where the server reads the certificate it presents.",
  executable: "The battle server program and its extra arguments.",
  ports: "The ports the server listens on; zero lets the manager choose.",
};

const FIELD_LABELS: Record<string, string> = {
  Region: "Region",
  Name: "Name",
  Host: "Host",
  CertsPath: "Certificates folder",
  "Executable.Path": "Executable path",
  "Executable.ExtraArgs": "Extra arguments",
  "Ports.Bs": "Battle server port",
  "Ports.WebSocket": "WebSocket port",
  "Ports.OutOfBand": "Out-of-band port",
};

export function labelFor(field: string): string {
  return FIELD_LABELS[field] ?? field;
}

export function sectionForField(field: string): SectionKey {
  if (field === "Region" || field === "Name") return "identity";
  if (field === "Host") return "network";
  if (field === "CertsPath") return "certificates";
  if (field.startsWith("Executable.")) return "executable";
  return "ports";
}
