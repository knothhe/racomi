package desktop

import "racomi/internal/cliinstall"

func (s *Service) GetCLIStatus() (cliinstall.Status, error) {
	installer, err := cliinstall.Current()
	if err != nil {
		return cliinstall.Status{}, err
	}
	return installer.Status()
}
func (s *Service) InstallCLI() (cliinstall.Status, error) {
	installer, err := cliinstall.Current()
	if err != nil {
		return cliinstall.Status{}, err
	}
	return installer.Install()
}
func (s *Service) UninstallCLI() (cliinstall.Status, error) {
	installer, err := cliinstall.Current()
	if err != nil {
		return cliinstall.Status{}, err
	}
	return installer.Uninstall()
}
