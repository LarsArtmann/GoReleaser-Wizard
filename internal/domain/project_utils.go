package domain

// RequiresMainPath returns true if project type requires main path.
func (pt ProjectType) RequiresMainPath() bool {
	return oneOf(pt, ProjectTypeCLI, ProjectTypeDesktop, ProjectTypeDaemon, ProjectTypeTool)
}

// GetGenerateActions returns whether actions should be generated.
func (spc *SafeProjectConfig) GetGenerateActions() bool {
	// Simple logic - generate actions for non-library types
	return !spc.ProjectType.IsLibrary()
}
