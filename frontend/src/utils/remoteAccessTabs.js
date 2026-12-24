export const getRemoteAccessTabs = ({
	isWindowsHost,
	canUseRemoteAccess,
	canUseRemoteActions,
	canReboot,
}) => ({
	terminal: canUseRemoteAccess,
	rdp: isWindowsHost && canUseRemoteAccess,
	actions: isWindowsHost ? Boolean(canUseRemoteActions) : Boolean(canReboot),
});
