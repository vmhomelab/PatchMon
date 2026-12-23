export const getRemoteAccessTabs = ({
	isWindowsHost,
	canUseRemoteAccess,
	canUseRemoteActions,
}) => ({
	terminal: canUseRemoteAccess,
	rdp: isWindowsHost && canUseRemoteAccess,
	actions: isWindowsHost && Boolean(canUseRemoteActions),
});
