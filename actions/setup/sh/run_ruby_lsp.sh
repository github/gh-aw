#!/usr/bin/env bash
# Hardened Solargraph stdio launcher installed as ruby-lsp/bin/gh-aw-solargraph.
# Solargraph normally evaluates checkout gemspecs, runs Bundler against the checkout Gemfile,
# requires plugins named by .solargraph.yml and loads RuboCop configuration from the checkout.
# This launcher disables each of those paths, refuses every subprocess and refuses to load Ruby
# code from outside the trusted Ruby and gem roots, so only pinned parser-level analysis remains.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
scratch="${TMPDIR:-/tmp}"
gem_home="${GH_AW_RUBY_LSP_GEM_HOME:-$root/gems}"
ruby_bin="${GH_AW_RUBY_LSP_RUBY:-ruby}"

read -r -d '' launcher <<'RUBY' || true
require 'rbconfig'

module GhAwRubyLSPGuard
  def self.canonical(path)
    File.realpath(path)
  rescue SystemCallError
    File.expand_path(path)
  end

  TRUSTED_ROOTS = ([
    RbConfig::CONFIG['rubylibprefix'], RbConfig::CONFIG['rubylibdir'], RbConfig::CONFIG['rubyarchdir'],
    RbConfig::CONFIG['sitedir'], RbConfig::CONFIG['vendordir']
  ] + ENV.fetch('GEM_PATH', '').split(File::PATH_SEPARATOR)).compact.reject(&:empty?).map { |path| canonical(path) }.uniq.freeze

  def self.trusted?(path)
    expanded = canonical(path.to_s)
    TRUSTED_ROOTS.any? { |root| expanded == root || expanded.start_with?(root + File::SEPARATOR) }
  end

  def self.check_feature!(feature)
    feature = feature.to_path if feature.respond_to?(:to_path)
    feature = feature.to_s
    untrusted = if feature.start_with?('/', '~', './', '../')
      !trusted?(feature)
    else
      $LOAD_PATH.any? { |entry| !trusted?(entry.respond_to?(:to_path) ? entry.to_path : entry) }
    end
    raise LoadError, "gh-aw Ruby LSP refuses to load untrusted Ruby code: #{feature}" if untrusted
  end

  def self.refuse!(*)
    raise NotImplementedError, 'gh-aw Ruby LSP does not start subprocesses'
  end
end

module Kernel
  alias_method :gh_aw_unguarded_require, :require
  alias_method :gh_aw_unguarded_load, :load
  alias_method :gh_aw_unguarded_open, :open

  def require(feature)
    GhAwRubyLSPGuard.check_feature!(feature)
    gh_aw_unguarded_require(feature)
  end

  def load(feature, *rest)
    GhAwRubyLSPGuard.check_feature!(feature)
    gh_aw_unguarded_load(feature, *rest)
  end

  # Trusted gems use require_relative internally; resolve it only from trusted files.
  def require_relative(feature)
    caller_file = caller_locations(1, 1).first&.absolute_path
    raise LoadError, "gh-aw Ruby LSP refuses require_relative from #{caller_file.inspect}" unless caller_file && GhAwRubyLSPGuard.trusted?(caller_file)
    require File.expand_path(feature, File.dirname(caller_file))
  end

  def open(target, *rest, &block)
    GhAwRubyLSPGuard.refuse! if target.is_a?(String) && target.start_with?('|')
    gh_aw_unguarded_open(target, *rest, &block)
  end

  %i[system spawn exec fork `].each do |name|
    define_method(name) { |*args, &block| GhAwRubyLSPGuard.refuse!(*args, &block) }
  end
  private :require, :load, :require_relative, :open, :system, :spawn, :exec, :fork, :`
end

class << Process
  %i[spawn exec fork daemon].each { |name| define_method(name) { |*args, &block| GhAwRubyLSPGuard.refuse!(*args, &block) } }
end

class << IO
  define_method(:popen) { |*args, &block| GhAwRubyLSPGuard.refuse!(*args, &block) }
  # Before Ruby 4, IO class readers and writers treat a leading '|' as a command.
  %i[read readlines foreach write binread binwrite].each do |name|
    original = instance_method(name)
    define_method(name) do |target, *args, **options, &block|
      GhAwRubyLSPGuard.refuse! if target.is_a?(String) && target.start_with?('|')
      options.empty? ? original.bind(self).call(target, *args, &block) : original.bind(self).call(target, *args, **options, &block)
    end
  end
end

require 'solargraph'

module Solargraph
  # Ignore .solargraph.yml and the global config: they select plugins, require paths and reporters.
  class Workspace::Config
    private

    def config_data
      default_config.merge(
        'include' => ['**/*.rb'],
        'exclude' => ['vendor/**/*', '.bundle/**/*', 'node_modules/**/*'],
        'require' => [], 'domains' => [], 'reporters' => [], 'require_paths' => [], 'plugins' => []
      )
    end
  end

  # Never evaluate gemspecs or require workspace-selected plugins.
  class Workspace
    def gemspecs
      []
    end

    def gemspec?
      false
    end

    private

    def generate_require_paths
      configured_require_paths
    end

    def require_plugins; end
  end

  # Never resolve the checkout bundle; Bundler evaluates the Gemfile as Ruby.
  class YardMap
    private

    def process_gemsets
      {}
    end
  end

  class Documentor
    def self.specs_from_bundle(_directory)
      raise BundleNotFoundError, 'gh-aw Ruby LSP does not load checkout bundles'
    end
  end

  # Diagnostics would run RuboCop, which loads .rubocop.yml and its require: entries.
  # An empty report still publishes diagnostics, which signals that the document is mapped.
  class Library
    def diagnose(_filename)
      []
    end
  end

  module LanguageServer
    class Host
      GH_AW_TOGGLES = %w[completion hover symbols definitions rename references folding highlights].freeze
      GH_AW_FORCED = { 'diagnostics' => true, 'formatting' => false, 'autoformat' => false, 'logLevel' => 'warn' }.freeze

      def options
        @options ||= default_configuration.merge(GH_AW_FORCED)
      end

      def configure(update)
        allowed = update.is_a?(Hash) ? update.select { |key, value| GH_AW_TOGGLES.include?(key) && [true, false].include?(value) } : {}
        @options = options.merge(allowed).merge(GH_AW_FORCED)
        logger.level = LOG_LEVELS['warn']
      end
    end

    module Message
      %w[
        textDocument/formatting textDocument/onTypeFormatting
        $/solargraph/document $/solargraph/search $/solargraph/checkGemVersion
        $/solargraph/documentGems $/solargraph/downloadCore $/solargraph/environment
      ].each { |path| send(:method_map).delete(path) }
    end
  end
end

require 'backport'
Backport.run do
  Signal.trap('INT') { Backport.stop }
  Signal.trap('TERM') { Backport.stop }
  Backport.prepare_stdio_server adapter: Solargraph::LanguageServer::Transport::Adapter
end
RUBY

exec env -i \
  PATH="${PATH:-/usr/local/bin:/usr/bin:/bin}" \
  HOME="$scratch" TMPDIR="$scratch" LANG=C.UTF-8 LC_ALL=C.UTF-8 \
  GEM_HOME="$gem_home" GEM_PATH="$gem_home" GEM_SPEC_CACHE="$scratch/gem-spec-cache" \
  SOLARGRAPH_CACHE="$scratch/solargraph-cache" SOLARGRAPH_GLOBAL_CONFIG=/dev/null XDG_CACHE_HOME="$scratch" \
  "$ruby_bin" -W0 -E UTF-8:UTF-8 -e "$launcher"
