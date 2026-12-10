#!/usr/bin/env ruby
# Runs the Go tests declared in the given test files, so a break check runs
# only the tests of the files it lists. `go test` takes packages, not files.
names = ARGV.flat_map { |f| File.read(f, encoding: "UTF-8").scan(/^func (Test\w+)\(/).flatten }.uniq
dirs = ARGV.map { |f| "./#{File.dirname(f)}" }.uniq
abort "no tests in #{ARGV.join(', ')}" if names.empty?
exec("go", "test", "-count=1", "-run", "^(#{names.join('|')})$", *dirs)
