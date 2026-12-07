const express = require('express')
const { z } = require('zod')

const app = express()
app.get('/', async (_req, res) => {
  const { default: width } = await import('string-width-cjs')
  res.json({ ok: z.boolean().parse(true), width: width('hi') })
})
