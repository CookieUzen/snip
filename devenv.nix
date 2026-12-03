{
  pkgs,
  lib,
  config,
  inputs,
  ...
}:

{
  # https://devenv.sh/basics/
  env.GREET = "devenv";

  # https://devenv.sh/packages/
  packages = [ pkgs.git pkgs.sqlc ];

  # https://devenv.sh/languages/
  languages.go.enable = true;

  # https://devenv.sh/processes/
  # processes.dev.exec = "${lib.getExe pkgs.watchexec} -n -- ls -la";

  # https://devenv.sh/services/
  # services.postgres.enable = true;

  # https://devenv.sh/scripts/
  scripts.hello.exec = ''
    echo hello from $GREET
  '';

  # https://devenv.sh/basics/
  enterShell = ''
    hello         # Run scripts directly
    git --version # Use packages
  '';

  # https://devenv.sh/tasks/
  # tasks = {
  #   "myproj:setup".exec = "mytool build";
  #   "devenv:enterShell".after = [ "myproj:setup" ];
  # };

  # https://devenv.sh/tests/
  enterTest = ''
    echo "Running tests"
    git --version | grep --color=auto "${pkgs.git.version}"
  '';

  # https://devenv.sh/git-hooks/
  scripts.check-sqlc.exec = ''
    sqlc generate
    if ! git diff --exit-code --quiet -- internal/db; then
      echo "sqlc: generated code out of date, rerun 'sqlc generate'"
      exit 1
    fi
  '';

  git-hooks.hooks.sqlc-check = {
    enable = true;
    name = "sqlc-generate-check";
    entry = "check-sqlc";
    language = "system";
    pass_filenames = false;
    # only run when inputs to codegen are touched
    files = "(^queries/.*\\.sql$|^migrations/.*\\.sql$|^sqlc\\.yaml$|^internal/db/.*\\.go$)";
  };

  # See full reference at https://devenv.sh/reference/options/
}
