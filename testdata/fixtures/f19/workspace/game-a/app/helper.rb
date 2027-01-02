# Synthetic F19 fixture (original MIT).
# rbs_inline: disabled
module Game
  class Base
    def base; 0; end
  end

  module Movable
    def move; 1; end
  end

  module Helpers
    def help; 2; end
  end

  module Logging
    def log; 3; end
  end

  class Helper
    class << self
      def build
        new
      end
    end

    def work
      DR.read_file("x")
      Movable
    end
  end

  class Runner
    def extra
      outputs[:scene]
    end

    private
    def hidden; 4; end
    public
    def shown; hidden; end
  end

  module Util
    module_function
    def unit(x)
      x
    end
  end
end

class Reopened
  def second; 2; end
end

class DynamicCases
  define_method(:made) { 1 }
  define_singleton_method(:made_one) { 2 }
  class_eval do
    def inner; 3; end
  end
  module_eval do
    def inner_two; 4; end
  end
  instance_eval do
    def inner_three; 5; end
  end
  eval("def eval_def; end")
  const_set(:DYN_CONST, 1)
  const_get(:DYN_CONST)
  remove_const(:DYN_CONST)
  send(:dyn_send)
  public_send(:dyn_public_send)
  attr :dyn_attr
  attr_reader *[:dynamic_reader]
  attr_reader dynamic_attribute_names
  alias_method :dyn_alias, :anything
end

module AliasModule
  def base; :base; end
  alias base_alias base
  module_function :base, :base_alias
end

class ConditionalCases
  if true
    def maybe; 1; end
  else
    def other; 2; end
  end
end

class VisibilityNamed
  def named; 1; end
  private :named
  def pub; 2; end
  def self.pub_class; 3; end
  private_class_method :pub_class
end

class SuperDynamic < some_factory()
end
