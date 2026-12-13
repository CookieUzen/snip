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
  packages = [ pkgs.git pkgs.sqlc pkgs.gofumpt ];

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
    # run only if something relevant is staged (deletions included) —
    # cannot live in `files`, since pre-commit drops deleted paths
    if ! git diff --cached --name-only \
        | grep -qE '(^queries/.*\.sql$|^migrations/.*\.sql$|^sqlc\.yaml$|^internal/db/.*\.go$)'; then
      exit 0
    fi

    if ! sqlc diff; then
      echo ""
      echo "sqlc: generated code is out of date."
      echo "      Run 'sqlc generate', then 'git add internal/db/' and recommit."
      exit 1
    fi
  '';

  git-hooks.hooks.sqlc-check = {
    enable = true;
    name = "sqlc-generate-check";
    entry = "check-sqlc";
    language = "system";
    pass_filenames = false;
    always_run = true;
  };

  # gofumpt is a stricter gofmt — replaces the default gofmt hook so
  # committed Go is formatted to a consistent, opinionated style.
  git-hooks.hooks.gofmt.enable = false;

  git-hooks.hooks.gofumpt = {
    enable = true;
    name = "gofumpt";
    entry = "gofumpt -l";
    files = "\.go$";
    pass_filenames = true;
  };

  git-hooks.hooks.govet.enable = true;

  # See full reference at https://devenv.sh/reference/options/
}
