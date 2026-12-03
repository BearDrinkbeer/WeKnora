<template>
  <div class="provider-tab">
    <t-loading :loading="loading" size="small">
      <t-alert
        v-if="view"
        :theme="sourceTheme"
        :message="`${t(`userManagement.configSource.${view.source}`)} — ${t(`userManagement.configSourceHint.${view.source}`)}`"
        class="source-alert"
      />

      <section class="provider-card">
        <div class="provider-card__head">
          <span class="provider-card__title">{{ t('userManagement.ldap.enable') }}</span>
          <t-switch v-model="form.enabled" :disabled="saving" />
        </div>
        <p class="provider-card__hint">{{ t('userManagement.ldap.enableHint') }}</p>
      </section>

      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.sectionConnection') }}</h3>
        <div class="field-grid">
          <t-form-item :label="t('userManagement.ldap.host')">
            <t-input
              v-model="form.host"
              :disabled="saving"
              :placeholder="t('userManagement.ldap.hostPlaceholder')"
            />
            <p class="field-hint">{{ t('userManagement.ldap.hostHint') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.port')">
            <t-input-number v-model="form.port" :min="1" :max="65535" :disabled="saving" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.useTls')">
            <t-switch v-model="form.use_tls" :disabled="saving || form.start_tls" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.startTls')">
            <t-switch v-model="form.start_tls" :disabled="saving || form.use_tls" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.skipTlsVerify')">
            <t-switch v-model="form.skip_tls_verify" :disabled="saving" />
            <p class="field-hint">{{ t('userManagement.ldap.skipTlsVerifyHint') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.timeoutSeconds')">
            <t-input-number v-model="form.timeout_seconds" :min="0" :max="120" :disabled="saving" />
          </t-form-item>
        </div>
      </section>

      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.sectionBinding') }}</h3>
        <div class="field-grid">
          <t-form-item :label="t('userManagement.ldap.bindDn')">
            <t-input
              v-model="form.bind_dn"
              :disabled="saving"
              placeholder="CN=svc,OU=Service,DC=example,DC=com"
            />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.bindPassword')">
            <t-input
              v-model="form.bind_password"
              type="password"
              autocomplete="new-password"
              :disabled="saving || form.clear_bind_password"
              :placeholder="
                view?.has_bind_password
                  ? t('userManagement.ldap.bindPasswordKeep')
                  : t('userManagement.ldap.bindPassword')
              "
            />
            <t-checkbox
              v-if="view?.has_bind_password"
              v-model="form.clear_bind_password"
              :disabled="saving"
            >
              {{ t('userManagement.ldap.bindPasswordClear') }}
            </t-checkbox>
          </t-form-item>
        </div>
      </section>

      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.sectionSearch') }}</h3>
        <div class="field-grid">
          <t-form-item :label="t('userManagement.ldap.baseDn')">
            <t-input v-model="form.base_dn" :disabled="saving" placeholder="DC=example,DC=com" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userSearchBase')">
            <t-input
              v-model="form.user_search_base"
              :disabled="saving"
              placeholder="OU=Users,DC=example,DC=com"
            />
            <p class="field-hint">{{ t('userManagement.ldap.userSearchBaseHint') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userFilter')" class="field-grid__full">
            <t-input v-model="form.user_filter" :disabled="saving" />
            <p class="field-hint">{{ t('userManagement.ldap.userFilterHint') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userNameAttr')">
            <t-input v-model="form.user_name_attr" :disabled="saving" placeholder="sAMAccountName" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userEmailAttr')">
            <t-input v-model="form.user_email_attr" :disabled="saving" placeholder="mail" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userDisplayAttr')">
            <t-input v-model="form.user_display_attr" :disabled="saving" placeholder="displayName" />
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.userGroupAttr')">
            <t-input v-model="form.user_group_attr" :disabled="saving" placeholder="memberOf" />
            <p class="field-hint">{{ t('userManagement.ldap.userGroupAttrHint') }}</p>
          </t-form-item>
        </div>
      </section>

      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.sectionProvisioning') }}</h3>
        <div class="field-grid">
          <t-form-item :label="t('userManagement.ldap.autoCreateUser')">
            <t-switch v-model="form.auto_create_user" :disabled="saving" />
            <p class="field-hint">{{ t('userManagement.ldap.autoCreateUserHint') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.defaultTenantMode')">
            <t-input v-model="form.default_tenant_mode" :disabled="saving" />
            <p class="field-hint">{{ t('userManagement.ldap.defaultTenantModeHint') }}</p>
          </t-form-item>
        </div>
      </section>

      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.sectionGroupMapping') }}</h3>
        <p class="provider-card__hint group-mapping__hint">
          {{ t('userManagement.ldap.groupMappingHint') }}
        </p>
        <ul class="group-mapping__rules">
          <li>{{ t('userManagement.ldap.groupMappingRuleViewer') }}</li>
          <li>{{ t('userManagement.ldap.groupMappingRulePersonal') }}</li>
          <li>{{ t('userManagement.ldap.groupMappingRulePromotion') }}</li>
          <li>{{ t('userManagement.ldap.groupMappingRuleRemoval') }}</li>
        </ul>
        <p v-if="!form.group_mappings.length" class="field-hint">
          {{ t('userManagement.ldap.groupMappingEmpty') }}
        </p>
        <div
          v-for="(row, index) in form.group_mappings"
          :key="row.key"
          class="group-mapping__row"
        >
          <t-input
            v-model="row.group"
            :disabled="saving"
            :placeholder="t('userManagement.ldap.groupMappingGroupPlaceholder')"
            class="group-mapping__group"
          />
          <t-select
            :model-value="row.tenant_name"
            :options="tenantOptions"
            :loading="tenantsLoading"
            :disabled="saving"
            :placeholder="t('userManagement.ldap.groupMappingWorkspacePlaceholder')"
            filterable
            creatable
            clearable
            class="group-mapping__tenant"
            @change="(value) => onTenantChange(row, value)"
          />
          <t-button
            variant="text"
            theme="danger"
            :disabled="saving"
            @click="removeMapping(index)"
          >
            {{ t('userManagement.ldap.groupMappingRemove') }}
          </t-button>
        </div>
        <p class="field-hint">{{ t('userManagement.ldap.groupMappingWorkspaceHint') }}</p>
        <t-button variant="outline" :disabled="saving" @click="addMapping">
          {{ t('userManagement.ldap.groupMappingAdd') }}
        </t-button>
      </section>

      <!-- Probe panel. Without credentials this only exercises connectivity and
           the service bind; supplying them additionally verifies the user
           search and a real bind. -->
      <section class="provider-card">
        <h3 class="provider-section">{{ t('userManagement.ldap.testConnection') }}</h3>
        <div class="field-grid">
          <t-form-item :label="t('userManagement.ldap.testUsername')">
            <t-input
              v-model="probe.username"
              :disabled="testing"
              :placeholder="t('userManagement.ldap.testUsernamePlaceholder')"
            />
            <p class="field-hint">{{ t('userManagement.ldap.testWithCredentials') }}</p>
          </t-form-item>
          <t-form-item :label="t('userManagement.ldap.testPassword')">
            <t-input
              v-model="probe.password"
              type="password"
              autocomplete="new-password"
              :disabled="testing"
            />
          </t-form-item>
        </div>
      </section>

      <t-alert v-if="testResult" :theme="testResult.success ? 'success' : 'error'" class="source-alert">
        <template #message>
          <div class="probe">
            <div class="probe__title">
              {{ testResult.success ? t('userManagement.ldap.serviceOk') : t('userManagement.ldap.testConnection') }}
            </div>
            <div class="probe__message">{{ testResult.message }}</div>
            <dl v-if="probeRows.length" class="probe__list">
              <template v-for="row in probeRows" :key="row.label">
                <dt>{{ row.label }}</dt>
                <dd>{{ row.value }}</dd>
              </template>
            </dl>
            <ul v-if="testResult.warnings?.length" class="probe__warnings">
              <li v-for="w in testResult.warnings" :key="w">{{ w }}</li>
            </ul>
          </div>
        </template>
      </t-alert>

      <t-alert theme="info" :message="t('userManagement.ldap.ldapLoginNote')" class="source-alert" />

      <div class="provider-actions">
        <t-button variant="outline" :loading="testing" :disabled="saving" @click="runTest">
          {{ testing ? t('userManagement.ldap.testing') : t('userManagement.ldap.testConnection') }}
        </t-button>
        <t-button theme="primary" :loading="saving" @click="save">
          {{ saving ? t('userManagement.ldap.saving') : t('userManagement.ldap.save') }}
        </t-button>
      </div>
    </t-loading>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import {
  getLDAPProvider,
  testLDAPProvider,
  updateLDAPProvider,
  listManagedTenants,
  type LDAPGroupMapping,
  type LDAPProviderView,
  type LDAPTestResponse,
  type ManagedTenantOption,
} from '@/api/system/user-management'

const { t } = useI18n()

const view = ref<LDAPProviderView | null>(null)
const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const testResult = ref<LDAPTestResponse | null>(null)

interface MappingRow {
  key: number
  group: string
  tenant_id: number
  tenant_name: string
}

let mappingKeySeed = 0
function newMappingRow(m?: LDAPGroupMapping): MappingRow {
  return {
    key: ++mappingKeySeed,
    group: m?.group ?? '',
    tenant_id: m?.tenant_id ?? 0,
    tenant_name: m?.tenant_name ?? '',
  }
}

const tenants = ref<ManagedTenantOption[]>([])
const tenantsLoading = ref(false)
const tenantOptions = computed(() =>
  tenants.value.map((tn) => ({ label: tn.name, value: tn.name })),
)

function addMapping() {
  form.group_mappings.push(newMappingRow())
}

function removeMapping(index: number) {
  form.group_mappings.splice(index, 1)
}

/**
 * Picking an existing workspace pins tenant_id; typing a new name (creatable)
 * clears tenant_id so the server creates that workspace on first login.
 */
function onTenantChange(row: MappingRow, value: unknown) {
  const name = typeof value === 'string' ? value.trim() : ''
  if (!name) {
    row.tenant_id = 0
    row.tenant_name = ''
    return
  }
  const match = tenants.value.find((tn) => tn.name === name)
  if (match) {
    row.tenant_id = match.id
    row.tenant_name = match.name
  } else if (!(row.tenant_id > 0 && row.tenant_name === name)) {
    row.tenant_id = 0
    row.tenant_name = name
  }
}

/** Trim, drop fully blank rows and duplicate groups; submit shape for the API. */
function normalizedMappings(): LDAPGroupMapping[] {
  const seen = new Set<string>()
  const out: LDAPGroupMapping[] = []
  for (const row of form.group_mappings) {
    const group = row.group.trim()
    const tenantName = row.tenant_name.trim()
    if (!group && !tenantName) continue
    const dedupeKey = group.toLowerCase()
    if (seen.has(dedupeKey)) continue
    seen.add(dedupeKey)
    const m: LDAPGroupMapping = { group }
    if (row.tenant_id > 0) m.tenant_id = row.tenant_id
    if (tenantName) m.tenant_name = tenantName
    out.push(m)
  }
  return out
}

async function loadTenants() {
  tenantsLoading.value = true
  try {
    tenants.value = (await listManagedTenants()).tenants ?? []
  } catch (error) {
    MessagePlugin.warning(
      error instanceof Error && error.message
        ? `${t('userManagement.ldap.tenantsLoadFailed')}: ${error.message}`
        : t('userManagement.ldap.tenantsLoadFailed'),
    )
  } finally {
    tenantsLoading.value = false
  }
}

const form = reactive({
  enabled: false,
  host: '',
  port: 389,
  use_tls: false,
  start_tls: false,
  skip_tls_verify: false,
  bind_dn: '',
  bind_password: '',
  clear_bind_password: false,
  base_dn: '',
  user_search_base: '',
  user_filter: '',
  user_name_attr: '',
  user_email_attr: '',
  user_display_attr: '',
  user_group_attr: '',
  group_mappings: [] as MappingRow[],
  auto_create_user: false,
  default_tenant_mode: '',
  timeout_seconds: 0,
})

const probe = reactive({ username: '', password: '' })

const sourceTheme = computed(() => {
  switch (view.value?.source) {
    case 'database':
      return 'success'
    case 'environment':
      return 'warning'
    default:
      return 'info'
  }
})

const probeRows = computed(() => {
  const r = testResult.value
  if (!r) return []
  const rows: Array<{ label: string; value?: string }> = []
  if (r.user_dn) rows.push({ label: 'DN', value: r.user_dn })
  if (r.detected_subject_attribute) {
    rows.push({
      label: t('userManagement.ldap.detectedSubjectAttribute'),
      value: r.detected_subject_attribute,
    })
  }
  for (const [key, value] of Object.entries(r.attributes ?? {})) {
    rows.push({ label: `${t('userManagement.ldap.attributes')}: ${key}`, value })
  }
  if (r.groups?.length) {
    rows.push({ label: t('userManagement.ldap.groups'), value: r.groups.join('\n') })
  }
  return rows
})

function applyView(v: LDAPProviderView) {
  view.value = v
  form.enabled = v.enabled
  form.host = v.host || ''
  form.port = v.port || 389
  form.use_tls = v.use_tls
  form.start_tls = v.start_tls
  form.skip_tls_verify = v.skip_tls_verify
  form.bind_dn = v.bind_dn || ''
  form.bind_password = ''
  form.clear_bind_password = false
  form.base_dn = v.base_dn || ''
  form.user_search_base = v.user_search_base || ''
  form.user_filter = v.user_filter || ''
  form.user_name_attr = v.user_name_attr || ''
  form.user_email_attr = v.user_email_attr || ''
  form.user_display_attr = v.user_display_attr || ''
  form.user_group_attr = v.user_group_attr || ''
  form.group_mappings = (v.group_mappings ?? []).map((m) => newMappingRow(m))
  form.auto_create_user = v.auto_create_user
  form.default_tenant_mode = v.default_tenant_mode || ''
  form.timeout_seconds = v.timeout_seconds || 0
}

async function load() {
  loading.value = true
  try {
    applyView(await getLDAPProvider())
  } catch (error) {
    MessagePlugin.error(
      error instanceof Error && error.message
        ? `${t('userManagement.ldap.loadFailed')}: ${error.message}`
        : t('userManagement.ldap.loadFailed'),
    )
  } finally {
    loading.value = false
  }
}

/**
 * validate mirrors the server-side checks so the operator gets the message
 * inline instead of after a round-trip. The server remains authoritative.
 */
function validate(): boolean {
  if (!form.host.trim()) {
    MessagePlugin.warning(t('userManagement.ldap.requiredHost'))
    return false
  }
  if (!form.base_dn.trim()) {
    MessagePlugin.warning(t('userManagement.ldap.requiredBaseDn'))
    return false
  }
  if (form.use_tls && form.start_tls) {
    MessagePlugin.warning(t('userManagement.ldap.tlsConflict'))
    return false
  }
  for (const row of form.group_mappings) {
    const hasGroup = !!row.group.trim()
    const hasTenant = !!row.tenant_name.trim()
    if (hasGroup !== hasTenant) {
      MessagePlugin.warning(t('userManagement.ldap.groupMappingIncomplete'))
      return false
    }
  }
  return true
}

async function save() {
  if (!validate()) return
  saving.value = true
  try {
    const updated = await updateLDAPProvider({
      enabled: form.enabled,
      host: form.host.trim(),
      port: form.port,
      use_tls: form.use_tls,
      start_tls: form.start_tls,
      skip_tls_verify: form.skip_tls_verify,
      bind_dn: form.bind_dn.trim(),
      // Omit to keep the stored password; clear_bind_password is the only way
      // to actually drop it.
      bind_password:
        form.clear_bind_password || !form.bind_password ? undefined : form.bind_password,
      base_dn: form.base_dn.trim(),
      user_search_base: form.user_search_base.trim(),
      user_filter: form.user_filter.trim(),
      user_name_attr: form.user_name_attr.trim(),
      user_email_attr: form.user_email_attr.trim(),
      user_display_attr: form.user_display_attr.trim(),
      user_group_attr: form.user_group_attr.trim(),
      group_mappings: normalizedMappings(),
      auto_create_user: form.auto_create_user,
      default_tenant_mode: form.default_tenant_mode.trim(),
      timeout_seconds: form.timeout_seconds,
      clear_bind_password: form.clear_bind_password,
    })
    applyView(updated)
    MessagePlugin.success(t('userManagement.ldap.saveSuccess'))
  } catch (error) {
    MessagePlugin.error(
      error instanceof Error && error.message
        ? `${t('userManagement.ldap.saveFailed')}: ${error.message}`
        : t('userManagement.ldap.saveFailed'),
    )
  } finally {
    saving.value = false
  }
}

async function runTest() {
  testing.value = true
  testResult.value = null
  try {
    testResult.value = await testLDAPProvider({
      username: probe.username.trim() || undefined,
      password: probe.password || undefined,
    })
  } catch (error) {
    MessagePlugin.error(error instanceof Error && error.message ? error.message : String(error))
  } finally {
    testing.value = false
  }
}

onMounted(() => {
  void load()
  void loadTenants()
})
</script>

<style scoped>
.provider-tab {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.source-alert {
  margin-bottom: 12px;
}

.provider-card {
  padding: 16px 18px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 8px;
  background: var(--td-bg-color-container);
  margin-bottom: 16px;
}

.provider-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.provider-card__title {
  font-size: 14px;
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.provider-card__hint {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--td-text-color-secondary);
}

.provider-section {
  margin: 0 0 14px;
  font-size: 14px;
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.field-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 0 20px;
}

.field-grid__full {
  grid-column: 1 / -1;
}

.field-hint {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--td-text-color-secondary);
}

.provider-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  padding-top: 4px;
}

.probe__title {
  font-weight: 600;
}

.probe__message {
  margin-top: 2px;
  font-size: 12px;
}

.probe__list {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 2px 10px;
  margin: 8px 0 0;
  font-size: 12px;
}

.probe__list dt {
  color: var(--td-text-color-secondary);
}

.probe__list dd {
  margin: 0;
  word-break: break-all;
  white-space: pre-line;
}

.probe__warnings {
  margin: 8px 0 0;
  padding-left: 18px;
  font-size: 12px;
}

.group-mapping__hint {
  margin: 0 0 8px;
}

.group-mapping__rules {
  margin: 0 0 12px;
  padding-left: 18px;
  font-size: var(--app-text-xs);
  line-height: 1.7;
  color: var(--td-text-color-secondary);
}

.group-mapping__row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 10px;
}

.group-mapping__group,
.group-mapping__tenant {
  flex: 1 1 0;
  min-width: 0;
}
</style>
