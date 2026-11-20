/* eslint-env node */
// eslint-disable-next-line @typescript-eslint/no-var-requires
const { defineConfig } = require('eslint-define-config')

module.exports = defineConfig({
  env: {
    browser: true,
    es2021: true,
  },
  extends: [
    'eslint:recommended',
    'plugin:react/recommended',
    'plugin:@typescript-eslint/recommended',
    'plugin:react/jsx-runtime',
  ],
  // Архитектура по слоям (Feature-Sliced Design): app → pages → widgets → features → entities → shared.
  overrides: [
    {
      // Слой pages импортирует только нижележащие слои: widgets, features, entities, shared
      files: ['src/pages/**'],
      rules: {
        'no-restricted-imports': [
          'error',
          { patterns: [{ group: ['@/app', '@/app/*'], message: 'Импорт из вышестоящего слоя (app) нарушает архитектуру: перенесите общий код ниже.' }] },
        ],
      },
    },
    {
      // Слой widgets импортирует только нижележащие слои: features, entities, shared
      files: ['src/widgets/**'],
      rules: {
        'no-restricted-imports': [
          'error',
          { patterns: [{ group: ['@/app', '@/app/*', '@/pages', '@/pages/*'], message: 'Импорт из вышестоящего слоя (app, pages) нарушает архитектуру: перенесите общий код ниже.' }] },
        ],
      },
    },
    {
      // Слой features импортирует только нижележащие слои: entities, shared
      files: ['src/features/**'],
      rules: {
        'no-restricted-imports': [
          'error',
          { patterns: [{ group: ['@/app', '@/app/*', '@/pages', '@/pages/*', '@/widgets', '@/widgets/*'], message: 'Импорт из вышестоящего слоя (app, pages, widgets) нарушает архитектуру: перенесите общий код ниже.' }] },
        ],
      },
    },
    {
      // Слой entities импортирует только нижележащие слои: shared
      files: ['src/entities/**'],
      rules: {
        'no-restricted-imports': [
          'error',
          { patterns: [{ group: ['@/app', '@/app/*', '@/pages', '@/pages/*', '@/widgets', '@/widgets/*', '@/features', '@/features/*'], message: 'Импорт из вышестоящего слоя (app, pages, widgets, features) нарушает архитектуру: перенесите общий код ниже.' }] },
        ],
      },
    },
    {
      // Слой shared импортирует только нижележащие слои: —
      files: ['src/shared/**'],
      rules: {
        'no-restricted-imports': [
          'error',
          { patterns: [{ group: ['@/app', '@/app/*', '@/pages', '@/pages/*', '@/widgets', '@/widgets/*', '@/features', '@/features/*', '@/entities', '@/entities/*'], message: 'Импорт из вышестоящего слоя (app, pages, widgets, features, entities) нарушает архитектуру: перенесите общий код ниже.' }] },
        ],
      },
    },
  ],
  parser: '@typescript-eslint/parser',
  parserOptions: {
    ecmaVersion: 'latest',
    sourceType: 'module',
  },
  ignorePatterns: ['src/shared/graphql/gql/*'],
  plugins: ['react', '@typescript-eslint'],
  rules: {
    'react/prop-types': 'off',
  },
})
