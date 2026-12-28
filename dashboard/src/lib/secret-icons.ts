import { createStoredSwitch } from './stored-switch'

export const { set: setSecretIcons, useSwitch: useSecretIcons } = createStoredSwitch('keysy-secret-icons')
