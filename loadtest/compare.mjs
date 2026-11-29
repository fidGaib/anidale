#!/usr/bin/env node
/**
 * Таблица по итогам k6: время по страницам и операциям.
 *
 *   node loadtest/compare.mjs results/node-load-….json                  # один прогон
 *   node loadtest/compare.mjs results/node-load-….json results/go-load-….json   # сравнение
 *
 * При сравнении рядом с каждым значением — изменение второго прогона относительно первого:
 * отрицательное — быстрее.
 */
import { readFileSync } from 'node:fs'
import path from 'node:path'

const files = process.argv.slice(2)
if (!files.length || files.length > 2) {
  console.error('Укажите один или два файла с итогами k6 (loadtest/results/*.json)')
  process.exit(1)
}

const runs = files.map((file) => ({ name: path.basename(file, '.json'), metrics: JSON.parse(readFileSync(file, 'utf8')).metrics }))

const values = (run, key) => run.metrics[key]?.values
const fmt = (value, unit = '') => (value === undefined || Number.isNaN(value) ? '—' : `${value.toFixed(value >= 100 ? 0 : 1)}${unit}`)
const delta = (a, b) => {
  if (a === undefined || b === undefined || a === 0) return ''
  const change = ((b - a) / a) * 100
  return ` (${change > 0 ? '+' : ''}${change.toFixed(0)}%)`
}

const cell = (key, stat, unit) => {
  const first = values(runs[0], key)?.[stat]
  if (runs.length === 1) return fmt(first, unit)
  const second = values(runs[1], key)?.[stat]
  return `${fmt(first, unit)} → ${fmt(second, unit)}${delta(first, second)}`
}

const table = (title, rows) => {
  const widths = rows[0].map((_, column) => Math.max(...rows.map((row) => String(row[column]).length)))
  console.log(`\n${title}`)
  for (const [index, row] of rows.entries()) {
    console.log(row.map((value, column) => String(value).padEnd(widths[column])).join('  '))
    if (index === 0) console.log(widths.map((width) => '-'.repeat(width)).join('  '))
  }
}

console.log(runs.length === 1 ? runs[0].name : `${runs[0].name}  →  ${runs[1].name}`)

table('Итого', [
  ['метрика', 'значение'],
  ['запросов/с', cell('http_reqs', 'rate')],
  ['страниц/с', cell('iterations', 'rate')],
  ['запрос med, мс', cell('http_req_duration', 'med')],
  ['запрос p95, мс', cell('http_req_duration', 'p(95)')],
  ['запрос p99, мс', cell('http_req_duration', 'p(99)')],
  ['HTTP-ошибки', cell('http_req_failed', 'rate')],
  ['GraphQL-ошибки', cell('gql_errors', 'rate')],
  ['пропущено страниц', cell('dropped_iterations', 'count')],
])

const tagged = (prefix) =>
  [...new Set(runs.flatMap((run) => Object.keys(run.metrics)))]
    .filter((key) => key.startsWith(`${prefix}{op:`) || key.startsWith(`${prefix}{page:`))
    .sort((a, b) => (values(runs[0], b)?.['p(95)'] ?? 0) - (values(runs[0], a)?.['p(95)'] ?? 0))

const breakdown = (title, prefix) =>
  table(title, [
    ['', 'med, мс', 'p95, мс', 'p99, мс', 'max, мс'],
    ...tagged(prefix).map((key) => [
      key.slice(key.indexOf(':') + 1, -1),
      cell(key, 'med'),
      cell(key, 'p(95)'),
      cell(key, 'p(99)'),
      cell(key, 'max'),
    ]),
  ])

breakdown('Страницы (по убыванию p95)', 'page_duration')
breakdown('Операции GraphQL (по убыванию p95)', 'http_req_duration')
