#!/usr/bin/env node
/**
 * Достаёт из клиента тексты GraphQL-операций ровно в том виде, в каком их отправляет браузер
 * (вместе с нужными фрагментами), и замораживает их в queries.json.
 *
 * Нагрузочные сценарии берут запросы только отсюда. Поэтому Node- и Go-сервер получают
 * одинаковые запросы, и сравнение честное. Перегенерировать после изменения запросов клиента:
 *   node loadtest/extract-queries.mjs
 */
import { createRequire } from 'node:module'
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const documentsDir = path.join(here, '..', 'client', 'src', 'shared', 'graphql', 'documents')
// graphql берём из зависимостей клиента: отдельной установки не нужно
const require = createRequire(path.join(here, '..', 'client', 'package.json'))
const { parse, print, visit } = require('graphql')

const sources = readdirSync(documentsDir)
  .filter((name) => name.endsWith('.ts'))
  .flatMap((name) => {
    const text = readFileSync(path.join(documentsDir, name), 'utf8')
    return [...text.matchAll(/graphql\(`([\s\S]*?)`\)/g)].map((match) => match[1])
  })

const fragments = new Map()
const operations = new Map()
for (const source of sources) {
  for (const definition of parse(source).definitions) {
    if (definition.kind === 'FragmentDefinition') fragments.set(definition.name.value, definition)
    else if (definition.kind === 'OperationDefinition' && definition.name) operations.set(definition.name.value, definition)
  }
}

/** Все фрагменты, которые использует узел, включая вложенные. */
const usedFragments = (node, found = new Set()) => {
  visit(node, {
    FragmentSpread(spread) {
      const name = spread.name.value
      if (found.has(name)) return
      const fragment = fragments.get(name)
      if (!fragment) throw new Error(`Фрагмент ${name} не найден`)
      found.add(name)
      usedFragments(fragment, found)
    },
  })
  return found
}

const result = {}
for (const [name, operation] of [...operations].sort(([a], [b]) => a.localeCompare(b))) {
  const parts = [operation, ...[...usedFragments(operation)].sort().map((fragment) => fragments.get(fragment))]
  result[name] = parts.map((part) => print(part)).join('\n\n')
}

writeFileSync(path.join(here, 'queries.json'), `${JSON.stringify(result, null, 2)}\n`)
console.log(`queries.json: ${Object.keys(result).length} операций, ${fragments.size} фрагментов`)
