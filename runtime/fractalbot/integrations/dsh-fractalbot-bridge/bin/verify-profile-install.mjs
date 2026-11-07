#!/usr/bin/env node
import { describeProfileInstall, inspectProfileInstall } from '../lib/profile-install.js'

const profile = process.argv[2] ?? process.env.DSH_PROFILE ?? `${process.env.HOME}/.dsh/profiles/desktop`
const result = await inspectProfileInstall({ profile })
console.log(describeProfileInstall(result))
if (!result.ok) process.exitCode = 1
