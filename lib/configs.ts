import { t } from '@lingui/core/macro'
import { useQuery } from '@tanstack/react-query'
import { config as api } from './core/api'
import { coreKey } from './core/query'
import { formatErrorMessage } from './errors'
import { compareText } from './format'
import { ask, dataDir, message, prompt } from './shell'
import {
    type ConfigFile,
    Status as ConfigStatus,
} from './shell/bindings/github.com/rclone/rclone-ui/core/config/models'

export type { ConfigFile }
export { ConfigStatus }

export function useConfig() {
    return useQuery({ queryKey: coreKey('config', 'Get'), queryFn: () => api.Get() })
}

/**
 * Asks for a password, twice when it is a new one. Returns null when the user cancels or the two
 * entries differ.
 */
export async function promptPassword(
    text: string,
    { confirm = true } = {}
): Promise<string | null> {
    const title = t`Config Password`
    const password = await prompt({ title, message: text, sensitive: true })
    if (!password) return null
    if (!confirm) return password
    const again = await prompt({ title, message: t`Enter the password again.`, sensitive: true })
    if (again === null) return null
    if (again !== password) {
        await message(t`The passwords are not the same.`, { title, kind: 'error' })
        return null
    }
    return password
}

/**
 * Unlocks the config, which is encrypted and locked. Asks for the password until it is right or
 * the user gives up. After a wrong password, the core's reason shows above the question. Returns
 * true when the config was unlocked.
 */
export async function unlockConfig(): Promise<boolean> {
    const question = t`Your rclone config is encrypted. Enter the password to access it.`
    let refusal = ''
    while (true) {
        const password = await promptPassword(refusal ? `${refusal}\n\n${question}` : question, {
            confirm: false,
        })
        if (!password) return false
        let unlocked: ConfigFile
        try {
            unlocked = await api.Unlock(password, false)
        } catch (error) {
            refusal = formatErrorMessage(error)
            continue
        }
        if (unlocked.skipPasswordSavePrompt) return true
        const save = t`Save`
        const skip = t`Never ask for this config`
        const choice = await message(t`Save the password in the system keychain?`, {
            title: t`Config Password`,
            buttons: { ok: save, cancel: t`Don't save`, extra: skip },
        })
        if (choice === save) await api.Unlock(password, true)
        if (choice === skip) await api.SkipPasswordSavePrompt()
        return true
    }
}

export function askToRemember(): Promise<boolean> {
    return ask(t`Save the password in the system keychain?`, {
        title: t`Config Password`,
        okLabel: t({
            message: 'Save',
            comment: "Button: keeps the config's password in the system keychain.",
        }),
        cancelLabel: t`Don't save`,
    })
}

/**
 * The config file's text, for the editor. A locked config is encrypted, so pass `enabled` false
 * until it is unlocked. The text isn't kept after the editor closes.
 */
export function useConfigText(enabled: boolean) {
    return useQuery({
        queryKey: coreKey('config', 'ReadText'),
        queryFn: () => api.ReadText(),
        enabled,
        gcTime: 0,
    })
}

/**
 * The config files that the app can switch to: rclone's default file first, then the other .conf
 * files in its folder, sorted as the remotes are.
 */
export function useConfigFiles() {
    return useQuery({
        queryKey: coreKey('config', 'Files'),
        queryFn: () => api.Files(),
        select: (files) =>
            [...files].sort(
                (a, b) => Number(b.isDefault) - Number(a.isDefault) || compareText(a.name, b.name)
            ),
    })
}

/**
 * The scope of what a page saves in local storage: the data folder, then the open config file, so
 * that each file keeps its own. rclone's default file adds nothing, so what was saved before files
 * could be switched still loads. It is undefined until the list of files is known.
 */
export function useStorageScope(): string | undefined {
    const files = useConfigFiles()
    if (files.isPending) return undefined
    const file = files.data?.find((f) => f.open && !f.isDefault)?.name
    return file ? `${dataDir()}:${file}` : dataDir()
}

export function readConfigText(): Promise<string> {
    return api.ReadText()
}

/** Replaces the config file's text. The core refuses text that rclone can't read. */
export async function writeConfigText(text: string): Promise<void> {
    await api.WriteText(text)
}

export async function exportConfig(path: string): Promise<void> {
    await api.Export(path)
}

/** Encrypts the config with a new password, and saves it in the keychain when `remember` is set. */
export async function setConfigPassword(password: string, remember: boolean): Promise<void> {
    await api.SetPassword(password, remember)
}

export async function removeConfigPassword(): Promise<void> {
    await api.RemovePassword()
}

/** Checks the config's current password and saves it in the keychain. */
export async function rememberConfigPassword(password: string): Promise<void> {
    await api.Unlock(password, true)
}

/** Sets the command that prints the config's password. An empty command removes it. */
export async function setPasswordCommand(command: string): Promise<void> {
    await api.SetPasswordCommand(command)
}

export async function forgetConfigPassword(): Promise<void> {
    await api.ForgetPassword()
}
