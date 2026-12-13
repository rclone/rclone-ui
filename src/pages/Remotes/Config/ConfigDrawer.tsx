import {
    Button,
    cn,
    Drawer,
    DrawerBody,
    DrawerContent,
    Textarea,
    Select,
    SelectItem,
} from '@heroui/react'
import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import { useMutation, useQuery } from '@tanstack/react-query'
import { FileText as FileTextIcon } from '@zappicon/react'
import { useEffect, useState } from 'react'
import {
    type ConfigFile,
    ConfigStatus,
    readConfigText,
    useConfigText,
    writeConfigText,
} from '../../../../lib/configs'
import { SystemService } from '../../../../lib/shell/bindings/github.com/rclone/rclone-ui/app'
import { formatErrorMessage, onErrorDialog, refusedFields } from '../../../../lib/errors'
import Alert from '../../../components/Alert'
import { toneButton } from '../../../components/look/buttons'
import { IconTile } from '../../../components/look/IconTile'
import { SectionTitle } from '../../../components/look/SectionTitle'
import {
    SHEET_COLUMN,
    SheetFooter,
    SheetHeader,
    sheetClass,
} from '../../../components/SettingsWindow'
import { toastSuccess } from '../../../components/toast'
import { useUnsavedChanges } from '../../../components/unsaved'
import { WINDOWS } from '../../../routes'
import ConfigPanel from './ConfigPanel'

export default function ConfigDrawer({
    onClose,
    isOpen,
    config,
}: {
    onClose: () => void
    isOpen: boolean
    config: ConfigFile | null
}) {
    const [edited, setEdited] = useState(false)
    const unsaved = useUnsavedChanges(isOpen && edited)
    const requestClose = async () => {
        if (await unsaved.confirm()) onClose()
    }
    return (
        <Drawer
            isOpen={isOpen}
            placement="bottom"
            size="full"
            onClose={requestClose}
            hideCloseButton={true}
        >
            <DrawerContent className={sheetClass()}>
                {(close) =>
                    config ? (
                        <EditForm
                            config={config}
                            close={close}
                            onEdited={setEdited}
                            forget={unsaved.forget}
                        />
                    ) : (
                        <Header />
                    )
                }
            </DrawerContent>
        </Drawer>
    )
}

const showSaveError = onErrorDialog(t`Could not save config`)

function EditForm({
    config,
    close,
    onEdited,
    forget,
}: {
    config: ConfigFile
    close: () => void
    onEdited: (edited: boolean) => void
    forget: () => void
}) {
    const [text, setText] = useState<string | null>(null)
    const [base, setBase] = useState('')

    const readable =
        config.status !== ConfigStatus.StatusNeedsPassword &&
        config.status !== ConfigStatus.StatusMissing
    const textQuery = useConfigText(readable)
    const shownText = text ?? textQuery.data ?? ''
    const [textError, setTextError] = useState<string>()

    const onTextChange = (value: string) => {
        if (text === null) setBase(textQuery.data ?? '')
        setText(value)
        setTextError(undefined)
    }

    const edited = text !== null && text !== base
    useEffect(() => {
        onEdited(edited)
    }, [edited, onEdited])
    useEffect(() => () => onEdited(false), [onEdited])

    const files = useQuery({
        queryKey: ['local-config-files', config.path],
        queryFn: () => SystemService.ConfigFiles(),
        staleTime: 0,
    })
    const activeFile = config.path.split(/[\\/]/).pop() ?? ''
    const switchProfile = useMutation({
        mutationFn: (name: string) => SystemService.SwitchConfig(name),
        onError: onErrorDialog('Could not switch config files'),
    })

    const saveMutation = useMutation({
        mutationFn: async () => {
            if (!textQuery.isSuccess || text === null || text === base) return
            const current = await readConfigText()
            if (current !== base) {
                throw new Error(
                    t`The file changed on disk after you opened it (a sign-in was refreshed, or another program saved it). Close the editor and open it again, then redo your change.`
                )
            }
            await writeConfigText(text)
        },
        onSuccess: () => {
            forget()
            close()
            toastSuccess(t`The config was saved.`)
        },
        onError: (error) => {
            const refused = refusedFields(error).text
            if (refused) {
                setTextError(refused)
                return
            }
            return showSaveError(error)
        },
    })

    return (
        <>
            <Header />
            <DrawerBody>
                <div className={cn(SHEET_COLUMN, 'flex flex-col gap-6 py-2')}>
                    <ConfigPanel />
                    <Select
                        label="Config profile"
                        placeholder={activeFile}
                        selectedKeys={files.data?.includes(activeFile) ? [activeFile] : []}
                        isDisabled={edited || saveMutation.isPending || switchProfile.isPending}
                        isLoading={files.isFetching}
                        isInvalid={files.isError}
                        errorMessage="Could not list config files"
                        onOpenChange={(open) => {
                            if (open) void files.refetch()
                        }}
                        onSelectionChange={(keys) => {
                            if (keys === 'all') return
                            const name = Array.from(keys)[0]
                            if (typeof name === 'string' && name !== activeFile)
                                switchProfile.mutate(name)
                        }}
                    >
                        {(files.data ?? []).map((name) => (
                            <SelectItem key={name}>{name}</SelectItem>
                        ))}
                    </Select>
                    <section aria-labelledby="config-text" className="flex flex-col gap-3">
                        <SectionTitle
                            id="config-text"
                            title={t({
                                message: 'Text',
                                comment: "Title of the editor of the config file's text.",
                            })}
                            description={
                                readable && !textQuery.isError
                                    ? t`Renaming a section deletes that remote and makes a new one, and whatever used the old one stops working. To rename a remote, use its edit page.`
                                    : undefined
                            }
                        />
                        {readable && textQuery.isError ? (
                            <Alert color="danger" variant="faded" title={t`The text can't be read`}>
                                <p className="text-small">{formatErrorMessage(textQuery.error)}</p>
                            </Alert>
                        ) : readable ? (
                            <Textarea
                                aria-label={t({
                                    message: 'Content',
                                    comment: "The config file's text, in an editor.",
                                })}
                                value={shownText}
                                onValueChange={onTextChange}
                                minRows={16}
                                maxRows={40}
                                isDisabled={!textQuery.isSuccess}
                                isInvalid={!!textError}
                                errorMessage={textError}
                                classNames={{
                                    input: 'font-mono text-small leading-relaxed',
                                    inputWrapper: 'p-4',
                                }}
                                spellCheck="false"
                            />
                        ) : (
                            <p className="px-4 py-6 text-center rounded-2xl text-small text-default-500 bg-default-100/60">
                                {config.status === ConfigStatus.StatusMissing
                                    ? t`The file isn't there yet. Rclone makes it when a remote is added.`
                                    : t`Unlock the config to edit its text.`}
                            </p>
                        )}
                    </section>
                </div>
            </DrawerBody>
            <SheetFooter>
                <Button variant="flat" onPress={close}>
                    <Trans>Close</Trans>
                </Button>
                <Button
                    color="primary"
                    className={toneButton(WINDOWS.remotes.tone)}
                    isLoading={saveMutation.isPending}
                    isDisabled={!edited}
                    onPress={() => saveMutation.mutate()}
                >
                    <Trans>Save changes</Trans>
                </Button>
            </SheetFooter>
        </>
    )
}

function Header() {
    return (
        <SheetHeader
            tile={<IconTile icon={FileTextIcon} tone={WINDOWS.remotes.tone} size="xl" />}
            title={t`Config file`}
            description={t`Rclone's own config file, which the rclone command in your terminal uses too.`}
        />
    )
}
