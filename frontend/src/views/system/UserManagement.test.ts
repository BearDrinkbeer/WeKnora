import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test, type TestContext } from 'node:test'
import { compileScript, compileTemplate, parse } from '@vue/compiler-sfc'
import { ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import type { ListManagedUsersResponse, ManagedUser } from '@/api/system/user-management'

function makeManagedUser(index: number, overrides: Partial<ManagedUser> = {}): ManagedUser {
  const padded = String(index).padStart(2, '0')
  return {
    id: `u-${padded}`,
    username: `user-${padded}`,
    email: `user-${padded}@example.com`,
    avatar: '',
    tenant_id: 1,
    tenant_name: 'Workspace',
    is_active: true,
    is_system_admin: index === 1,
    can_access_all_tenants: false,
    auth_source: 'local',
    has_local_password: true,
    created_at: `2026-01-${padded}T00:00:00Z`,
    updated_at: `2026-01-${padded}T00:00:00Z`,
    ...overrides,
  }
}

function mountLocalUsersTab(
  t: TestContext,
  getImpl: (url: string) => Promise<unknown>,
) {
  const f = fixture(t)
  const apiSource = readFileSync(new URL('../../api/system/user-management.ts', import.meta.url), 'utf8')
  const userMgmtApi = f.evaluate(`const { URLSearchParams } = require('node:url');\n${apiSource}`, {
    'node:url': { URLSearchParams },
    '@/utils/request': {
      get: getImpl,
      post: async () => ({ success: true }),
      put: async () => ({}),
      del: async () => ({ success: true }),
    },
  })
  return {
    f,
    ...f.component(
      new URL('./user-management/LocalUsersTab.vue', import.meta.url),
      {
        'vue-i18n': {
          useI18n: () => ({
            t: (key: string) => key,
            locale: ref('en-US'),
          }),
        },
        'tdesign-vue-next': {
          MessagePlugin: { success() {}, error() {} },
        },
        '@/api/auth': {
          getAuthConfig: async () => ({ complex_password_enabled: false }),
        },
        '@/api/system': {
          resetUserPassword: async () => ({}),
        },
        '@/api/system/user-management': userMgmtApi,
        '@/stores/auth': {
          useAuthStore: () => ({ currentUserId: 'u-01' }),
        },
        '@/utils/passwordPolicy': {
          newPasswordRules: () => [],
        },
      },
    ),
  }
}

for (const [label, relPath] of [
  ['UserManagement.vue', './UserManagement.vue'],
  ['LocalUsersTab.vue', './user-management/LocalUsersTab.vue'],
  ['OidcTab.vue', './user-management/OidcTab.vue'],
  ['LdapTab.vue', './user-management/LdapTab.vue'],
] as const) {
  test(`${label} SFC template compiles cleanly against script bindings`, () => {
    const source = readFileSync(new URL(relPath, import.meta.url), 'utf8')
    const { descriptor, errors } = parse(source, { filename: label })
    assert.deepEqual(errors, [])
    const script = compileScript(descriptor, { id: `check-${label}` })
    const template = compileTemplate({
      source: descriptor.template!.content,
      filename: label,
      id: `check-${label}`,
      compilerOptions: { bindingMetadata: script.bindings },
    })
    assert.deepEqual(template.errors, [])
  })
}

test('UserManagement mounts with local tab selected by default', t => {
  const f = fixture(t)
  const { vm } = f.component(new URL('./UserManagement.vue', import.meta.url), {
    'vue-i18n': {
      useI18n: () => ({ t: (key: string) => key }),
    },
  })
  assert.equal(vm.activeTab, 'local')
})

test('LocalUsersTab loads paginated users and resets to page 1 on keyword search', async t => {
  const roster: ManagedUser[] = [
    ...Array.from({ length: 24 }, (_, i) => makeManagedUser(i + 1)),
    makeManagedUser(25, {
      id: 'u-25-legacy',
      username: 'founder_alice',
      email: 'alice@legacy.example',
      is_active: false,
    }),
  ]
  const requestedUrls: string[] = []

  const { vm } = mountLocalUsersTab(t, async (url: string) => {
    requestedUrls.push(url)
    const parsed = new URL(url, 'http://localhost')
    assert.equal(parsed.pathname, '/api/v1/system/admin/users')
    const offset = Number(parsed.searchParams.get('offset') ?? '0')
    const limit = Number(parsed.searchParams.get('limit') ?? '20')
    const keyword = (parsed.searchParams.get('keyword') ?? '').toLowerCase()
    const matched = roster.filter(
      u => !keyword || u.username.toLowerCase().includes(keyword) || u.email.toLowerCase().includes(keyword),
    )
    return {
      total: matched.length,
      users: matched.slice(offset, offset + limit),
      stats: {
        total: matched.length,
        active: matched.filter(u => u.is_active).length,
        disabled: matched.filter(u => !u.is_active).length,
        admins: matched.filter(u => u.is_system_admin).length,
        ldap_users: matched.filter(u => u.auth_source === 'ldap').length,
        oidc_users: matched.filter(u => u.auth_source === 'oidc').length,
      },
    } satisfies ListManagedUsersResponse
  })

  await flush()
  assert.equal(requestedUrls.at(-1), '/api/v1/system/admin/users?offset=0&limit=20')
  assert.equal(vm.users.length, 20)
  assert.equal(vm.stats.total, 25)

  vm.onPageChange({ current: 2, previous: 1, pageSize: 20 })
  await flush()
  assert.equal(vm.page, 2)
  assert.equal(requestedUrls.at(-1), '/api/v1/system/admin/users?offset=20&limit=20')
  assert.equal(vm.users.length, 5)

  vm.keyword = 'alice'
  vm.reload()
  await flush()
  assert.equal(vm.page, 1)
  assert.equal(requestedUrls.at(-1), '/api/v1/system/admin/users?keyword=alice&offset=0&limit=20')
  assert.deepEqual(
    vm.users.map((u: ManagedUser) => u.id),
    ['u-25-legacy'],
  )
})
