export const blankTemplates: Record<string, string> = {
  drawio: 'PG14ZmlsZSBob3N0PSJhcHAuZGlhZ3JhbXMubmV0IiB0eXBlPSJkZXZpY2UiPjxkaWFncmFtIGlkPSJvY3AtYmxhbmsiIG5hbWU9IlBhZ2UtMSI+PG14R3JhcGhNb2RlbCBkeD0iMTIwMCIgZHk9IjgwMCIgZ3JpZD0iMSIgZ3JpZFNpemU9IjEwIiBndWlkZXM9IjEiIHRvb2x0aXBzPSIxIiBjb25uZWN0PSIxIiBhcnJvd3M9IjEiIGZvbGQ9IjEiIHBhZ2U9IjEiIHBhZ2VTY2FsZT0iMSIgcGFnZVdpZHRoPSI4MjciIHBhZ2VIZWlnaHQ9IjExNjkiIG1hdGg9IjAiIHNoYWRvdz0iMCI+PHJvb3Q+PG14Q2VsbCBpZD0iMCIvPjxteENlbGwgaWQ9IjEiIHBhcmVudD0iMCIvPjwvcm9vdD48L214R3JhcGhNb2RlbD48L2RpYWdyYW0+PC9teGZpbGU+',
  excalidraw: 'eyJ0eXBlIjoiZXhjYWxpZHJhdyIsInZlcnNpb24iOjIsInNvdXJjZSI6Im9jcCIsImVsZW1lbnRzIjpbXSwiYXBwU3RhdGUiOnsidmlld0JhY2tncm91bmRDb2xvciI6IiNmZmZmZmYifSwiZmlsZXMiOnt9fQ==',
}

export function blankTemplate(extension: string | undefined): ArrayBuffer | undefined {
  const encoded = extension ? blankTemplates[extension.toLowerCase()] : undefined
  if (!encoded) return undefined
  const binary = atob(encoded)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes.buffer
}
