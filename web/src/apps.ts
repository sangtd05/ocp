const appsByExtension: Record<string, string> = {
  drawio: 'drawio',
  excalidraw: 'excalidraw'
}

export function appForExtension(extension: string | undefined): string | undefined {
  return extension ? appsByExtension[extension.toLowerCase()] : undefined
}
