const appsByExtension: Record<string, string> = {
  docx: 'wordcraft',
  doc: 'wordcraft',
  odt: 'wordcraft',
  rtf: 'wordcraft',
  xlsx: 'gridcraft',
  xls: 'gridcraft',
  ods: 'gridcraft',
  csv: 'gridcraft',
  tsv: 'gridcraft',
  pptx: 'deckcraft',
  ppt: 'deckcraft',
  potx: 'deckcraft',
  ppsx: 'deckcraft',
  pdf: 'pdfcraft',
  drawio: 'drawio',
  excalidraw: 'excalidraw'
}

export function appForExtension(extension: string | undefined): string | undefined {
  return extension ? appsByExtension[extension.toLowerCase()] : undefined
}
